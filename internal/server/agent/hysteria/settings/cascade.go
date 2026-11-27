package hysteriasettings

import (
	"errors"
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
	hyconfig "laz/internal/common/protocol/hysteria/config"

	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/common/model"
)

const CascadeOutbound = hyconfig.CascadeOutbound

// CascadeConfiguration overlays the embedded-client outbound without changing
// authentication, certificates, masquerade or the server's existing protections.
// Existing ACL entries keep priority; cascade rules replace only the fallback.
func CascadeConfiguration(raw []byte, policy cascade.Policy, countries map[string]bool) ([]byte, error) {
	policy, err := cascade.Normalize(policy, model.NodeTypeNativeHy2, countries)
	if err != nil {
		return nil, err
	}
	var config map[string]any
	if err = yaml.Unmarshal(raw, &config); err != nil {
		return nil, err
	}
	if config == nil {
		return nil, errors.New("empty Hysteria configuration")
	}
	if err = hyconfig.StripCascade(config); err != nil {
		return nil, err
	}
	acl, ok := config["acl"].(map[string]any)
	if !ok {
		acl = map[string]any{}
	}
	if acl["file"] != nil || acl["rulesFile"] != nil {
		return nil, errors.New("external ACL files must be imported before enabling cascade")
	}
	rules, _ := acl["rules"].([]any)
	if inline, ok := acl["inline"].([]any); ok {
		for _, rule := range inline {
			value, ok := rule.(string)
			if !ok {
				return nil, errors.New("invalid Hysteria ACL entry")
			}
			rules = append(rules, map[string]any{"legacy": value})
		}
	}
	delete(acl, "inline")
	outbounds, _ := config["outbounds"].([]any)
	for _, out := range outbounds {
		if entry, ok := out.(map[string]any); ok && entry["name"] == CascadeOutbound {
			return nil, errors.New("cascade outbound already exists in base configuration")
		}
	}
	outbounds = append(outbounds, map[string]any{"name": CascadeOutbound, "type": "hysteria2"})
	for _, rule := range policy.Rules {
		matches := make([]string, 0, len(rule.Values))
		for _, v := range rule.Values {
			function := "cidr"
			if rule.Kind == cascade.Country {
				function = "geoip"
				v = strings.ToLower(v)
			}
			if rule.Kind == cascade.Domain {
				function = "suffix"
			}
			matches = append(matches, fmt.Sprintf("%s(%q)", function, v))
		}
		outbound := "direct"
		if rule.Action == cascade.Tunnel {
			outbound = CascadeOutbound
		}
		rules = append(rules, map[string]any{"outbound": outbound, "match": strings.Join(matches, " || ")})
	}
	defaultOutbound := "direct"
	if policy.Default == cascade.Tunnel {
		defaultOutbound = CascadeOutbound
	}
	rules = append(rules, map[string]any{"outbound": defaultOutbound})
	acl["rules"] = rules
	config["acl"] = acl
	config["outbounds"] = outbounds
	return yaml.Marshal(config)
}
