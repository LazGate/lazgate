// Package cascade coordinates protocol adapters through the durable operation queue.
package cascade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/server/common/storageerrors"
	"net/netip"
	"reflect"
	"strings"
	"time"

	masqueConfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"

	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
)

type persistence interface {
	domain.Store
	EnsureCascadeUser(context.Context, util.UUID) (model.User, error)
	RotateCascadeCredential(context.Context, util.UUID, util.UUID, util.UUID) error
	RetireCascadeUser(context.Context, util.UUID) error
}
type Service struct {
	ApplyShoes   func(context.Context, operations.CascadeUpdate) error
	DownloadBase string
	Store        Store
	Connections  *connections.Service
	Execute      func(context.Context, util.UUID, string) (string, error)
	ReserveNodes func(context.Context, util.UUID, []util.UUID) error
}
type snapshot struct {
	State        domain.State
	PreviousLink *domain.Link
	Sources      []util.UUID
	Hysteria     bool
}

func (s *Service) stateStore() (persistence, error) {
	v, ok := s.Store.(persistence)
	if !ok {
		return nil, errors.New("cascade storage is unavailable")
	}
	return v, nil
}
func (s *Service) run(ctx context.Context, id util.UUID, script string) (string, error) {
	provisioning.SetStageTarget(ctx, id)
	if s.Execute != nil {
		return s.Execute(ctx, id, script)
	}
	return provisioning.RunNodeScript(ctx, s.Store, id, script)
}
func Countries() map[string]bool {
	m := map[string]bool{}
	for _, c := range provisioning.SupportedCountries() {
		m[c] = true
	}
	return m
}
func (s *Service) discover(ctx context.Context, id util.UUID) error {
	out, err := s.run(ctx, id, `set -eu
umask 077
install -d -m 700 /var/lib/lazgate-host
exec 9>/var/lib/lazgate-host/identity.lock
flock 9
if ! test -s /var/lib/lazgate-host/host-id; then cat /proc/sys/kernel/random/uuid > /var/lib/lazgate-host/host-id; fi
cat /var/lib/lazgate-host/host-id
cat /etc/machine-id
`)
	if err != nil {
		return err
	}
	fields := strings.Fields(out)
	if len(fields) != 2 {
		return errors.New("invalid host identity response")
	}
	host, err := util.Parse(fields[0])
	if err != nil {
		return err
	}
	st, err := s.stateStore()
	if err != nil {
		return err
	}
	return st.SaveCascadeHost(ctx, id, host, fields[1])
}

func (s *Service) Prepare(ctx context.Context, p *operations.CascadeUpdate) error {
	st, err := s.stateStore()
	if err != nil {
		return err
	}
	source, err := s.Store.GetNode(p.NodeID)
	if err != nil {
		return err
	}
	if source.Status == model.StatusDeleted {
		return errors.New("source server is deleted")
	}
	state, err := st.CascadeState(ctx)
	if err != nil {
		return err
	}
	state, err = s.reserveParticipants(ctx, p, state)
	if err != nil {
		return err
	}
	source, err = s.Store.GetNode(p.NodeID)
	if err != nil {
		return err
	}
	if source.Status != model.StatusActive && source.Status != model.StatusMaintenance {
		return errors.New("source server is not available for cascade changes")
	}
	var previous *domain.Link
	for _, m := range state.Memberships {
		if m.NodeID == p.NodeID {
			copy := m
			p.Previous = &copy
			for _, l := range state.Links {
				if l.ID == m.LinkID {
					copy := l
					previous = &copy
				}
			}
		}
	}
	if p.Detach || p.Rotate {
		if previous == nil {
			return errors.New("server has no cascade")
		}
		p.Plan.Link = *previous
	}
	if err = s.discoverAvailable(ctx, p.NodeID); err != nil {
		return err
	}
	if err = s.discoverAvailable(ctx, p.Plan.Link.ExitNodeID); err != nil {
		return err
	}
	// Discover only unverified aliases of either endpoint, never unrelated hosts.
	for _, n := range state.Nodes {
		if n.ID == p.NodeID || n.ID == p.Plan.Link.ExitNodeID || n.Status != model.StatusActive || !n.HostID.IsZero() {
			continue
		}
		for _, endpoint := range state.Nodes {
			if (endpoint.ID == p.NodeID || endpoint.ID == p.Plan.Link.ExitNodeID) && domain.SameManagementHost(n, endpoint) {
				if err = s.discover(ctx, n.ID); err != nil {
					return err
				}
				break
			}
		}
	}
	state, err = st.CascadeState(ctx)
	if err != nil {
		return err
	}
	state, err = s.reserveParticipants(ctx, p, state)
	if err != nil {
		return err
	}
	if p.Detach {
		link, remove, e := state.Detach(p.NodeID)
		if e != nil {
			return e
		}
		p.Plan.Link = link
		p.RemoveLink = remove
	} else {
		policy := p.Plan.Membership.Policy
		if p.Rotate {
			policy = p.Previous.Policy
		}
		p.Plan, err = state.Attach(p.NodeID, p.Plan.Link.ExitNodeID, policy, Countries())
		if err != nil {
			return err
		}
		if p.Rotate || p.Plan.ReplaceExit {
			p.Plan.Link.ConnectionID = p.OperationID.Derive("credential")
		}
		if !p.CascadeID.IsZero() {
			if !p.Plan.Membership.ID.IsZero() && p.Plan.Membership.ID != p.CascadeID {
				return errors.New("source already belongs to another cascade")
			}
			p.Plan.Membership.ID = p.CascadeID
		}
		if p.Name != "" {
			p.Plan.Membership.Name = p.Name
		}
		if source.Status == model.StatusMaintenance && p.Plan.CreateLink {
			return errors.New("Новый каскад требует проверки серверов. Верните сервер в работу")
		}
	}
	p.Shoes = source.Type == model.NodeTypeNativeShoes
	next := snapshot{State: state, PreviousLink: previous, Hysteria: p.Shoes || source.Type == model.NodeTypeNativeHy2, Sources: []util.UUID{p.NodeID}}
	for _, m := range state.Memberships {
		if m.LinkID == p.Plan.Link.ID && m.NodeID != p.NodeID {
			next.Sources = append(next.Sources, m.NodeID)
		}
	}
	if !next.Hysteria && !p.Detach {
		b, e := s.Store.GetAmneziaWGNodeConfig(p.Plan.Link.ExitNodeID)
		if e != nil {
			return e
		}
		for _, id := range next.Sources {
			n, e := s.Store.GetNode(id)
			if e != nil {
				return e
			}
			if n.Type == model.NodeTypeNativeAmneziaWG {
				a, e := s.Store.GetAmneziaWGNodeConfig(id)
				if e != nil {
					return e
				}
				if overlappingNetworks(a.ClientIPv4CIDR, b.ClientIPv4CIDR) {
					return errors.New("cascade servers must use different VPN subnets")
				}
			}
			if n.Type == model.NodeTypeNativeMasque {
				c, e := s.Store.GetMasqueNodeConfig(id)
				if e != nil {
					return e
				}
				cfg, e := masqueConfig.Decode([]byte(c.SettingsJSON))
				if e != nil {
					return e
				}
				if cfg.IP.Enabled && overlappingNetworks(cfg.IP.IPv4Pool, b.ClientIPv4CIDR) {
					return errors.New("cascade servers must use different VPN subnets")
				}
			}
		}
	}
	// The backup is idempotent and complete before the first mutation.
	p.UpdateTunnel = p.Rotate || p.Plan.CreateLink || p.Plan.ReplaceExit || (p.Detach && p.RemoveLink)
	p.UpdateRouting = p.Detach || p.Previous == nil || (!p.Rotate && !reflect.DeepEqual(p.Previous.Policy, p.Plan.Membership.Policy))
	if p.Plan.ReplaceExit && !next.Hysteria && previous != nil {
		old, e := s.Store.GetAmneziaWGNodeConfig(previous.ExitNodeID)
		if e != nil {
			return e
		}
		candidate, e := s.Store.GetAmneziaWGNodeConfig(p.Plan.Link.ExitNodeID)
		if e != nil {
			return e
		}
		p.UpdateRouting = p.UpdateRouting || old.OutgoingIPv6 != candidate.OutgoingIPv6
	}
	if err = s.planDelivery(p, next); err != nil {
		return err
	}
	if _, err = s.runOperation(ctx, *p, backupScript(*p, next.Hysteria)); err != nil {
		return err
	}
	p.Snapshot, err = json.Marshal(next)
	return err
}

func overlappingNetworks(a, b string) bool {
	x, e1 := netip.ParsePrefix(a)
	y, e2 := netip.ParsePrefix(b)
	return e1 == nil && e2 == nil && x.Overlaps(y)
}
func decode(p operations.CascadeUpdate) (snapshot, error) {
	var v snapshot
	err := json.Unmarshal(p.Snapshot, &v)
	return v, err
}
func (s *Service) Credentials(ctx context.Context, p operations.CascadeUpdate) error {
	if p.Detach {
		return nil
	}
	st, err := s.stateStore()
	if err != nil {
		return err
	}
	if _, err = st.EnsureCascadeUser(ctx, p.Plan.Link.UserID); err != nil {
		return err
	}
	n, err := s.Store.GetNode(p.Plan.Link.ExitNodeID)
	if err != nil {
		return err
	}
	_, err = s.Connections.EnsureSystemConnection(ctx, connections.ConnectionInput{UserID: p.Plan.Link.UserID, Node: n, Protocol: connections.EnrollmentProtocolForNode(n), Name: "cascade-" + p.Plan.Link.ConnectionID.String()[:8]}, p.Plan.Link.ConnectionID)
	return err
}
func (s *Service) CredentialsReady(ctx context.Context, p operations.CascadeUpdate) (bool, error) {
	if p.Detach {
		return true, nil
	}
	c, err := s.Store.GetConnection(p.Plan.Link.ConnectionID)
	if err != nil {
		return false, err
	}
	if p.ExitMaintenance {
		return c.DesiredStatus == model.ConnectionStatusActive, nil
	}
	ready := c.AppliedStatus == model.ConnectionStatusActive && c.AppliedVersionMS >= c.DesiredVersionMS
	if !ready {
		return false, s.Connections.EnsureSystemRefresh(ctx, c)
	}
	return true, nil
}
func (s *Service) Publish(ctx context.Context, p operations.CascadeUpdate) error {
	st, err := s.stateStore()
	if err != nil {
		return err
	}
	if p.Detach {
		if !p.Deferred {
			if _, err := s.runOperation(ctx, p, uninstall.CollectSharedScript()); err != nil {
				return err
			}
		}
		return st.RemoveCascade(ctx, p.NodeID)
	}
	if p.Rotate {
		old, err := decode(p)
		if err != nil {
			return err
		}
		return st.RotateCascadeCredential(ctx, p.Plan.Link.ID, old.PreviousLink.ConnectionID, p.Plan.Link.ConnectionID)
	}
	return st.PublishCascade(ctx, p.Plan)
}
func (s *Service) revoke(ctx context.Context, id util.UUID) error {
	c, err := s.Store.GetConnection(id)
	if errors.Is(err, storageerrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	n, err := s.Store.GetNode(c.NodeID)
	if err != nil {
		return err
	}
	if c.DesiredStatus != model.ConnectionStatusDeleted {
		_, err = s.Connections.DeleteConnection(ctx, c, n)
		if err != nil {
			return err
		}
		if n.Status == model.StatusMaintenance {
			return nil
		}
		return operations.ErrCascadePending
	}
	if n.Status == model.StatusMaintenance {
		return nil
	}
	if c.AppliedStatus != model.ConnectionStatusAbsent && c.AppliedStatus != model.ConnectionStatusDeleted {
		if err = s.Connections.EnsureSystemRefresh(ctx, c); err != nil {
			return err
		}
		return operations.ErrCascadePending
	}
	return nil
}
func (s *Service) Cleanup(ctx context.Context, p operations.CascadeUpdate) error {
	v, err := decode(p)
	if err != nil {
		return err
	}
	if (p.Rotate || p.Plan.ReplaceExit) && v.PreviousLink != nil {
		if err = s.revoke(ctx, v.PreviousLink.ConnectionID); err != nil {
			return err
		}
	}
	if p.Detach && p.RemoveLink {
		if err = s.revoke(ctx, p.Plan.Link.ConnectionID); err != nil {
			return err
		}
		st, e := s.stateStore()
		if e != nil {
			return e
		}
		if e = st.RetireCascadeUser(ctx, p.Plan.Link.UserID); e != nil {
			return e
		}
	}
	_, err = s.runOperation(ctx, p, "set -eu\nrm -rf "+util.ShellQuote(backupDir(p))+"\n")
	return err
}
func (s *Service) Rollback(ctx context.Context, p operations.CascadeUpdate) error {
	v, err := decode(p)
	if err != nil {
		return err
	}
	if _, err = s.runOperation(ctx, p, restoreScript(p, v.Hysteria)); err != nil {
		return err
	}
	if v.PreviousLink != nil && !p.Deferred {
		check := p
		check.Detach = false
		check.Plan.Link = *v.PreviousLink
		oldExit, e := s.Store.GetNode(check.Plan.Link.ExitNodeID)
		if e != nil {
			return e
		}
		check.ExitMaintenance = oldExit.Status == model.StatusMaintenance
		if err = s.Verify(ctx, check); err != nil {
			return err
		}
		if p.UpdateRouting {
			if err = s.verifyRouting(ctx, check, false); err != nil {
				return err
			}
		}
	}
	st, err := s.stateStore()
	if err != nil {
		return err
	}
	if p.Rotate && v.PreviousLink != nil {
		if err = st.RotateCascadeCredential(ctx, p.Plan.Link.ID, p.Plan.Link.ConnectionID, v.PreviousLink.ConnectionID); err != nil {
			return err
		}
	} else if p.Previous != nil && v.PreviousLink != nil {
		if err = st.PublishCascade(ctx, domain.Plan{Link: *v.PreviousLink, Membership: *p.Previous}); err != nil {
			return err
		}
	} else if !p.Detach {
		if err = st.RemoveCascade(ctx, p.NodeID); err != nil {
			return err
		}
	}
	if !p.Detach && (p.Plan.CreateLink || p.Rotate || p.Plan.ReplaceExit) {
		if err = s.revoke(ctx, p.Plan.Link.ConnectionID); err != nil {
			return err
		}
		if p.Plan.CreateLink {
			if err = st.RetireCascadeUser(ctx, p.Plan.Link.UserID); err != nil {
				return err
			}
		}
	}
	// Keep only the replay marker; old private configuration need not survive.
	_, err = s.runOperation(ctx, p, "set -eu\nfind "+util.ShellQuote(backupDir(p))+" -maxdepth 1 -type f ! -name restored ! -name ready -delete\n")
	return err
}
func (s *Service) Verify(ctx context.Context, p operations.CascadeUpdate) error {
	v, err := decode(p)
	if err != nil {
		return err
	}
	if p.Detach || !p.UpdateTunnel {
		return nil
	}
	if p.Deferred {
		return nil
	}
	if p.Shoes {
		_, err = s.runOperation(ctx, p, checkShoes)
		return err
	}
	if p.ExitMaintenance {
		script := "set -eu\nip link show lz-awg-out >/dev/null\n"
		if v.Hysteria {
			script = "set -eu\nsystemctl is-active --quiet hysteria-server\n"
		}
		_, err = s.runOperation(ctx, p, script)
		return err
	}
	script := "set -eu\n"
	if v.Hysteria {
		script += "systemctl is-active --quiet hysteria-server\ntimeout 25 hysteria -c /etc/hysteria/lazgate-cascade-client.yaml ping 1.1.1.1:443 >/dev/null 2>&1 || { echo 'Cascade authentication or outgoing connection check failed' >&2; exit 1; }\n"
	} else {
		config, e := s.Store.GetAmneziaWGNodeConfig(p.Plan.Link.ExitNodeID)
		if e != nil {
			return e
		}
		if p.ExitAmnezia != nil {
			config = *p.ExitAmnezia
		}
		address, e := netip.ParseAddr(config.ServerIPv4)
		if e != nil {
			return fmt.Errorf("invalid exit tunnel address: %w", e)
		}
		if !p.UpdateRouting {
			script += "/usr/local/bin/lazgate-cascade-utils verify-transport\n"
		}
		script += "curl --interface lz-awg-out --connect-timeout 2 --max-time 2 " + util.ShellQuote("http://"+address.String()+":9") + " >/dev/null 2>&1 || true\n"
		script += `for i in $(seq 1 20); do
 if awg show lz-awg-out latest-handshakes | awk '{if ($2 > 0) ok=1} END {exit !ok}'; then exit 0; fi
 sleep 1
done
echo 'Outgoing Amnezia handshake was not confirmed' >&2
exit 1
`
	}
	_, err = s.runOperation(ctx, p, script)
	return err
}

// NewRequest uses a stable deadline shared by all non-rollback steps.
func NewRequest(node, exit, actor util.UUID, policy domain.Policy, action string) operations.CascadeUpdate {
	return operations.CascadeUpdate{OperationID: util.New(), NodeID: node, Initiator: actor, DeadlineMS: time.Now().Add(operations.SettingsStepLifetime).UnixMilli(), Plan: domain.Plan{Link: domain.Link{ExitNodeID: exit}, Membership: domain.Membership{NodeID: node, Policy: policy}}, Detach: action == "detach", Rotate: action == "rotate"}
}
func backupDir(p operations.CascadeUpdate) string {
	return "/var/lib/lazgate-cascade/operations/" + p.OperationID.String()
}
func writeFile(path, content string) string {
	dir := util.ShellQuote(path[:strings.LastIndex(path, "/")])
	return fmt.Sprintf("test -d %s || install -d -m 755 %s\nprintf '%%s' %s > %s\nchmod 600 %s\n", dir, dir, util.ShellQuote(content), util.ShellQuote(path), util.ShellQuote(path))
}
