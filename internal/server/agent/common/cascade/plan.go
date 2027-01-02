// Package cascade plans explicit VPN memberships in shared outgoing links.
// Plans do not change live routing; execution must publish them only after the
// remote steps and connectivity checks have succeeded.
package cascade

import (
	"errors"
	"fmt"

	"net/netip"
	"sort"
	"strings"

	"laz/internal/common/country"
	"laz/internal/common/domainname"
	routing "laz/internal/common/protocol/cascade"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type Action = routing.Action

const (
	Direct = routing.Direct
	Tunnel = routing.Tunnel
)

type RuleKind = routing.RuleKind

const (
	Network = routing.Network
	Country = routing.Country
	Domain  = routing.Domain
)

type Rule = routing.Rule
type Policy = routing.Policy

// HostID is a verified host identity, not an IP address or SSH hostname.
type Node struct {
	ID     util.UUID
	HostID util.UUID
	Type   model.NodeType
	Status model.Status
	// ManagementHost is only a conservative hint until host identity is verified.
	ManagementHost string `json:"-"`
}

type Link struct {
	ID           util.UUID `json:"id"`
	HostID       util.UUID `json:"host_id"`
	ExitNodeID   util.UUID `json:"exit_node_id"`
	UserID       util.UUID `json:"user_id"`
	ConnectionID util.UUID `json:"connection_id"`
}

type Membership struct {
	ID          util.UUID `json:"id"`
	Name        string    `json:"name"`
	CreatedAtMS int64     `json:"created_at_ms"`
	UpdatedAtMS int64     `json:"updated_at_ms"`
	NodeID      util.UUID `json:"node_id"`
	LinkID      util.UUID `json:"link_id"`
	Policy      Policy    `json:"policy"`
}

type State struct {
	Nodes       []Node
	Links       []Link
	Memberships []Membership
}

// RelatedNodes includes every participant of a shared link touched by node.
func (s State) RelatedNodes(node util.UUID) []util.UUID {
	seen := map[util.UUID]bool{}
	var ids []util.UUID
	add := func(id util.UUID) {
		if !seen[id] {
			seen[id] = true
			ids = append(ids, id)
		}
	}
	for _, l := range s.Links {
		affected := l.ExitNodeID == node
		for _, m := range s.Memberships {
			if m.LinkID == l.ID && m.NodeID == node {
				affected = true
			}
		}
		if !affected {
			continue
		}
		add(l.ExitNodeID)
		for _, m := range s.Memberships {
			if m.LinkID == l.ID {
				add(m.NodeID)
			}
		}
	}
	return ids
}

type Plan struct {
	ReplaceExit bool
	Link        Link
	CreateLink  bool
	Membership  Membership
	LockNodeIDs []util.UUID
}

func Compatible(source, exit model.NodeType) bool {
	return source == model.NodeTypeNativeShoes && exit == model.NodeTypeNativeShoes || source == model.NodeTypeNativeHy2 && exit == model.NodeTypeNativeHy2 ||
		(source == model.NodeTypeNativeAmneziaWG || source == model.NodeTypeNativeMasque) && exit == model.NodeTypeNativeAmneziaWG
}

func validAction(a Action) bool { return a == Direct || a == Tunnel }

// Normalize rejects unsupported rules instead of silently changing their meaning.
// countries is the application's supported country-code set.
func Normalize(p Policy, source model.NodeType, countries map[string]bool) (Policy, error) {
	if !validAction(p.Default) {
		return Policy{}, errors.New("invalid default cascade action")
	}
	if len(p.Rules) > 256 {
		return Policy{}, errors.New("too many cascade rules")
	}
	out := Policy{Default: p.Default, Rules: make([]Rule, 0, len(p.Rules))}
	for i, r := range p.Rules {
		if !validAction(r.Action) || len(r.Values) == 0 || len(r.Values) > 256 {
			return Policy{}, fmt.Errorf("invalid cascade rule %d", i+1)
		}
		next := Rule{Kind: r.Kind, Action: r.Action}
		seen := map[string]bool{}
		for _, raw := range r.Values {
			v := strings.TrimSpace(raw)
			switch r.Kind {
			case Network:
				if ip, err := netip.ParseAddr(v); err == nil && ip.Zone() == "" && !ip.Is4In6() {
					v = netip.PrefixFrom(ip, ip.BitLen()).String()
				} else if prefix, err := netip.ParsePrefix(v); err == nil && !prefix.Addr().Is4In6() {
					v = prefix.Masked().String()
				} else {
					return Policy{}, fmt.Errorf("invalid network in rule %d", i+1)
				}
			case Country:
				v = strings.ToUpper(v)
				if !country.Valid(v) || !countries[v] {
					return Policy{}, fmt.Errorf("invalid country in rule %d", i+1)
				}
			case Domain:
				if source != model.NodeTypeNativeShoes && source != model.NodeTypeNativeHy2 {
					return Policy{}, errors.New("domain rules require Hysteria or Shoes")
				}
				var err error
				v, err = domainname.Suffix(v)
				if err != nil {
					return Policy{}, fmt.Errorf("invalid domain in rule %d", i+1)
				}
			default:
				return Policy{}, errors.New("unknown cascade rule kind")
			}
			if !seen[v] {
				seen[v] = true
				next.Values = append(next.Values, v)
			}
		}
		out.Rules = append(out.Rules, next)
	}
	return out, nil
}

func (s State) node(id util.UUID) (Node, bool) {
	for _, n := range s.Nodes {
		if n.ID == id && !id.IsZero() {
			return n, true
		}
	}
	return Node{}, false
}

// Attach reuses an AWG link on the host but only enrolls the requested VPN.
// The caller must serialize planning and reservation across LockNodeIDs and
// the host; a plan made from an unlocked snapshot is not an authorization to apply.
func (s State) Attach(sourceID, exitID util.UUID, policy Policy, countries map[string]bool) (Plan, error) {
	source, ok := s.node(sourceID)
	if !ok || source.HostID.IsZero() {
		return Plan{}, errors.New("source has no verified host identity")
	}
	exit, ok := s.node(exitID)
	if !ok || (exit.HostID.IsZero() && exit.Status != model.StatusMaintenance) {
		return Plan{}, errors.New("exit has no verified host identity")
	}
	if source.HostID == exit.HostID {
		return Plan{}, errors.New("cascade exit must be on another host")
	}
	if !Compatible(source.Type, exit.Type) {
		return Plan{}, errors.New("unsupported cascade protocol pair")
	}
	normalized, err := Normalize(policy, source.Type, countries)
	if err != nil {
		return Plan{}, err
	}
	plan := Plan{CreateLink: true, Membership: Membership{NodeID: source.ID, Policy: normalized}}
	for _, l := range s.Links {
		if l.HostID != source.HostID {
			continue
		}
		target, found := s.node(l.ExitNodeID)
		if !found {
			return Plan{}, errors.New("existing cascade exit is missing")
		}
		if target.Type != exit.Type {
			continue
		}
		if l.ExitNodeID != exit.ID {
			owned := false
			for _, m := range s.Memberships {
				if m.NodeID == source.ID && m.LinkID == l.ID {
					owned = true
					break
				}
			}
			if !owned {
				return Plan{}, errors.New("host already uses another exit of this protocol")
			}
			plan.ReplaceExit = true
			l.ExitNodeID = exit.ID
		}
		if !plan.CreateLink {
			return Plan{}, errors.New("host has duplicate outgoing links")
		}
		plan.Link, plan.CreateLink = l, false
	}
	if plan.CreateLink {
		id := util.New()
		plan.Link = Link{ID: id, HostID: source.HostID, ExitNodeID: exit.ID, UserID: id.Derive("user"), ConnectionID: id.Derive("connection")}
	}
	for _, m := range s.Memberships {
		if m.NodeID == source.ID {
			plan.Membership.ID = m.ID
			plan.Membership.Name = m.Name
			plan.Membership.CreatedAtMS = m.CreatedAtMS
		}
		if m.NodeID == source.ID && m.LinkID != plan.Link.ID {
			return Plan{}, errors.New("source already belongs to another cascade")
		}
	}
	if s.reaches(exit.HostID, source.HostID, map[util.UUID]bool{}) {
		return Plan{}, errors.New("cascade would create a host cycle")
	}
	plan.Membership.LinkID = plan.Link.ID
	locks := map[util.UUID]bool{exit.ID: true}
	for _, n := range s.Nodes {
		if n.HostID == source.HostID || (!exit.HostID.IsZero() && n.HostID == exit.HostID) {
			locks[n.ID] = true
		}
	}
	for id := range locks {
		plan.LockNodeIDs = append(plan.LockNodeIDs, id)
	}
	sort.Slice(plan.LockNodeIDs, func(i, j int) bool { return plan.LockNodeIDs[i].String() < plan.LockNodeIDs[j].String() })
	return plan, nil
}

func (s State) reaches(from, target util.UUID, seen map[util.UUID]bool) bool {
	if from.IsZero() {
		return false
	}
	if from == target {
		return true
	}
	if seen[from] {
		return false
	}
	seen[from] = true
	for _, l := range s.Links {
		if l.HostID == from {
			if n, ok := s.node(l.ExitNodeID); ok && s.reaches(n.HostID, target, seen) {
				return true
			}
		}
	}
	return false
}

// Detach only releases a shared link after its last explicit member leaves.
func (s State) Detach(nodeID util.UUID) (link Link, removeLink bool, err error) {
	var member *Membership
	for i := range s.Memberships {
		if s.Memberships[i].NodeID == nodeID {
			member = &s.Memberships[i]
			break
		}
	}
	if member == nil {
		return Link{}, false, errors.New("VPN is not enrolled in a cascade")
	}
	for _, l := range s.Links {
		if l.ID == member.LinkID {
			for _, m := range s.Memberships {
				if m.LinkID == l.ID && m.NodeID != nodeID {
					return l, false, nil
				}
			}
			return l, true, nil
		}
	}
	return Link{}, false, errors.New("cascade link is missing")
}

// Removal records the exact outgoing link authorized for removal. A shared
// credential belongs to all remaining participants until the last one leaves.
type Removal struct {
	Link Link `json:"link"`
	Last bool `json:"last"`
}

func (s State) PlanRemoval(node util.UUID) (Removal, error) {
	for _, l := range s.Links {
		if l.ExitNodeID == node {
			return Removal{}, errors.New("Сначала отключите или перенесите каскады, использующие этот сервер как выход.")
		}
	}
	for _, m := range s.Memberships {
		if m.NodeID == node {
			l, last, err := s.Detach(node)
			return Removal{Link: l, Last: last}, err
		}
	}
	return Removal{}, nil
}
