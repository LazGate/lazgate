package routing

import (
	"fmt"
	"strings"

	"laz/internal/server/common/model"
)

type AppleDomains struct {
	MatchDomains    []string
	MatchFQDNs      []string
	ExcludedDomains []string
	ExcludedFQDNs   []string
}

// Apple exclusions always win; reject rules whose first-match order says otherwise.
func AppleRelay(config model.RoutingConfig) (AppleDomains, error) {
	var out AppleDomains
	normalized, err := config.Normalized()
	if err != nil {
		return out, err
	}
	config = normalized
	if config.Default == model.RouteBlock {
		return out, fmt.Errorf("Apple Relay cannot block connections")
	}
	for i, rule := range config.Rules {
		if rule.Match != model.MatchDomain && rule.Match != model.MatchSuffix {
			return out, fmt.Errorf("Apple Relay requires domain rules; IP addresses and subnets are not supported")
		}
		if rule.Action == model.RouteBlock {
			return out, fmt.Errorf("Apple Relay cannot block connections")
		}
		if rule.Action == model.RouteDirect {
			for _, previous := range config.Rules[:i] {
				if previous.Action == model.RouteVPN && appleDomainsOverlap(previous, rule) {
					return out, fmt.Errorf("Apple Relay cannot preserve this rule order: domain exclusions always take priority")
				}
			}
		}
		value := strings.ToLower(rule.Value)
		if rule.Action == model.RouteDirect {
			if rule.Match == model.MatchDomain {
				out.ExcludedFQDNs = append(out.ExcludedFQDNs, value)
			} else {
				out.ExcludedDomains = append(out.ExcludedDomains, value)
			}
		} else if config.Default == model.RouteDirect {
			if rule.Match == model.MatchDomain {
				out.MatchFQDNs = append(out.MatchFQDNs, value)
			} else {
				out.MatchDomains = append(out.MatchDomains, value)
			}
		}
	}
	if config.Default == model.RouteDirect && len(out.MatchDomains)+len(out.MatchFQDNs) == 0 {
		return out, fmt.Errorf("Apple Relay needs at least one domain to send through the server")
	}
	return out, nil
}

func appleDomainsOverlap(a, b model.RoutingRule) bool {
	x, y := strings.ToLower(a.Value), strings.ToLower(b.Value)
	return x == y || a.Match == model.MatchSuffix && strings.HasSuffix(y, "."+x) || b.Match == model.MatchSuffix && strings.HasSuffix(x, "."+y)
}

// Seed an independent domain-only variant once, never discard rules during export.
func AppleRelayVariant(config model.RoutingConfig) (model.RoutingConfig, error) {
	out := model.RoutingConfig{Version: config.Version, Default: config.Default}
	for _, r := range config.Rules {
		if r.Match == model.MatchDomain || r.Match == model.MatchSuffix {
			out.Rules = append(out.Rules, r)
		} else if r.Action == model.RouteBlock {
			return out, fmt.Errorf("cannot convert IP blocking to Apple Relay")
		}
	}
	if config.Default == model.RouteVPN {
		for _, domain := range []string{"localhost", "local", "home.arpa"} {
			out.Rules = append([]model.RoutingRule{{Match: model.MatchSuffix, Value: domain, Action: model.RouteDirect}}, out.Rules...)
		}
	}
	normalized, err := out.Normalized()
	if err != nil {
		return out, err
	}
	_, err = AppleRelay(normalized)
	return normalized, err
}
