package hy2config

import "errors"

const CascadeOutbound = "lazgate-cascade"

// CascadeOverlay contains only generated routing, never client credentials.
// Ordinary ACL entries are kept separately as legacy entries by the compiler.
type CascadeOverlay struct {
	Rules []map[string]any `json:"rules"`
}

func ReadCascade(current map[string]any) (*CascadeOverlay, error) {
	outbounds, _ := current["outbounds"].([]any)
	found := false
	for _, raw := range outbounds {
		out, _ := raw.(map[string]any)
		if out["name"] == CascadeOutbound {
			if found || out["type"] != "hysteria2" {
				return nil, errors.New("invalid managed cascade outbound")
			}
			found = true
		}
	}
	if !found {
		return nil, nil
	}
	acl, _ := current["acl"].(map[string]any)
	rules, _ := acl["rules"].([]any)
	overlay := &CascadeOverlay{}
	for _, raw := range rules {
		rule, ok := raw.(map[string]any)
		if !ok {
			return nil, errors.New("invalid cascade ACL")
		}
		if _, legacy := rule["legacy"]; legacy {
			continue
		}
		copy := map[string]any{}
		for k, v := range rule {
			copy[k] = v
		}
		overlay.Rules = append(overlay.Rules, copy)
	}
	if len(overlay.Rules) == 0 {
		return nil, errors.New("managed cascade has no rules")
	}
	return overlay, nil
}

// StripCascade preserves the most recently applied ordinary VPN settings.
func StripCascade(current map[string]any) error {
	overlay, err := ReadCascade(current)
	if err != nil || overlay == nil {
		return err
	}
	outbounds, _ := current["outbounds"].([]any)
	kept := make([]any, 0, len(outbounds))
	for _, raw := range outbounds {
		out, _ := raw.(map[string]any)
		if out["name"] != CascadeOutbound {
			kept = append(kept, raw)
		}
	}
	current["outbounds"] = kept
	acl := current["acl"].(map[string]any)
	inline := []any{}
	for _, raw := range acl["rules"].([]any) {
		if v, ok := raw.(map[string]any)["legacy"]; ok {
			inline = append(inline, v)
		}
	}
	delete(acl, "rules")
	acl["inline"] = inline
	return nil
}

func MergeCascade(current map[string]any, overlay *CascadeOverlay) error {
	if overlay == nil {
		return nil
	}
	outbounds, _ := current["outbounds"].([]any)
	for _, raw := range outbounds {
		out, _ := raw.(map[string]any)
		if out["name"] == CascadeOutbound {
			return errors.New("cascade outbound name is reserved")
		}
	}
	current["outbounds"] = append(outbounds, map[string]any{"name": CascadeOutbound, "type": "hysteria2"})
	acl, _ := current["acl"].(map[string]any)
	if acl == nil {
		acl = map[string]any{}
	}
	rules := []any{}
	for _, raw := range asSlice(acl["inline"]) {
		rules = append(rules, map[string]any{"legacy": raw})
	}
	for _, r := range overlay.Rules {
		rules = append(rules, r)
	}
	delete(acl, "inline")
	acl["rules"] = rules
	current["acl"] = acl
	return nil
}

func asSlice(v any) []any {
	if a, ok := v.([]any); ok {
		return a
	}
	if a, ok := v.([]string); ok {
		out := make([]any, len(a))
		for i, s := range a {
			out[i] = s
		}
		return out
	}
	return nil
}
