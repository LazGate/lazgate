package model

import (
	"fmt"
	"net/netip"
	"strings"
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


func validAction(a RouteAction) bool { return a == RouteVPN || a == RouteDirect || a == RouteBlock }
func (p RoutingConfig) Validate() error {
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
			if r.Value == "" || strings.ContainsAny(r.Value, " :/\\\t\r\n") || strings.HasPrefix(r.Value, ".") || strings.HasSuffix(r.Value, ".") {
				return fmt.Errorf("rule %d: invalid domain", i)
			}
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
