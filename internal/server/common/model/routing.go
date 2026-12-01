package model

import (
	"fmt"
	"laz/internal/common/domainname"
	"net/netip"
)

type RouteAction string

const (
	RouteVPN    RouteAction = "vpn"
	RouteDirect RouteAction = "direct"
	RouteBlock  RouteAction = "block"
)

type RouteMatch string

const (
	MatchDomain RouteMatch = "domain"
	MatchSuffix RouteMatch = "domain_suffix"
	MatchIP     RouteMatch = "ip"
	MatchCIDR   RouteMatch = "cidr"
)

type RoutingRule struct {
	Match  RouteMatch  `json:"match"`
	Value  string      `json:"value"`
	Action RouteAction `json:"action"`
}

// RoutingConfig is the complete set of universal rules stored in each client profile.
type RoutingConfig struct {
	Version int           `json:"version"`
	Rules   []RoutingRule `json:"rules"`
	Default RouteAction   `json:"default"`
}

func validAction(a RouteAction) bool    { return a == RouteVPN || a == RouteDirect || a == RouteBlock }
func (p RoutingConfig) Validate() error { _, err := p.Normalized(); return err }

// Normalized returns an independent copy; rule order and actions are unchanged.
func (p RoutingConfig) Normalized() (RoutingConfig, error) {
	p.Rules = append([]RoutingRule(nil), p.Rules...)
	if err := p.normalize(); err != nil {
		return RoutingConfig{}, err
	}
	return p, nil
}

func (p *RoutingConfig) normalize() error {
	if p.Version != 1 {
		return fmt.Errorf("unsupported routing schema version")
	}
	if !validAction(p.Default) {
		return fmt.Errorf("invalid default routing action")
	}
	for i, r := range p.Rules {
		if !validAction(r.Action) {
			return fmt.Errorf("rule %d: invalid action", i)
		}
		switch r.Match {
		case MatchDomain, MatchSuffix:
			var value string
			var err error
			if r.Match == MatchSuffix {
				value, err = domainname.Suffix(r.Value)
			} else {
				value, err = domainname.Domain(r.Value)
			}
			if err != nil {
				return fmt.Errorf("rule %d: invalid domain: %w", i, err)
			}
			p.Rules[i].Value = value
		case MatchIP:
			if _, err := netip.ParseAddr(r.Value); err != nil {
				return fmt.Errorf("rule %d: invalid IP", i)
			}
		case MatchCIDR:
			if _, err := netip.ParsePrefix(r.Value); err != nil {
				return fmt.Errorf("rule %d: invalid CIDR", i)
			}
		default:
			return fmt.Errorf("rule %d: unsupported match", i)
		}
	}
	return nil
}
