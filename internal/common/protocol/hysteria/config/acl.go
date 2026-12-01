package hy2config

import "errors"

// ReadACLRules imports inline ACLs into the single rules representation without
// changing their order. External files require explicit import.
func ReadACLRules(acl map[string]any) ([]any, error) {
	for _, key := range []string{"file", "rulesFile"} {
		if v := acl[key]; v != nil && v != "" {
			return nil, errors.New("external ACL files must be imported before editing")
		}
	}
	readList := func(key string) ([]any, error) {
		if acl[key] == nil {
			return nil, nil
		}
		switch v := acl[key].(type) {
		case []any:
			return v, nil
		case []string:
			r := make([]any, len(v))
			for i, s := range v {
				r[i] = s
			}
			return r, nil
		default:
			return nil, errors.New("invalid ACL list")
		}
	}
	inline, err := readList("inline")
	if err != nil {
		return nil, err
	}
	rules, err := readList("rules")
	if err != nil {
		return nil, err
	}
	if len(inline) > 0 && len(rules) > 0 {
		return nil, errors.New("conflicting ACL sources: inline and rules")
	}
	result := make([]any, 0, len(inline)+len(rules))
	for _, raw := range rules {
		if _, ok := raw.(map[string]any); !ok {
			return nil, errors.New("invalid ACL rule")
		}
		result = append(result, raw)
	}
	for _, raw := range inline {
		s, ok := raw.(string)
		if !ok {
			return nil, errors.New("invalid inline ACL rule")
		}
		result = append(result, map[string]any{"legacy": s})
	}
	return result, nil
}

// OrdinaryACL imports rules editable by the ordinary settings form. Expression
// rules must first be handled by the managed cascade or explicitly imported.
func OrdinaryACL(acl map[string]any) ([]string, error) {
	rules, err := ReadACLRules(acl)
	if err != nil {
		return nil, err
	}
	result := make([]string, 0, len(rules))
	for _, raw := range rules {
		m := raw.(map[string]any)
		s, ok := m["legacy"].(string)
		if !ok || len(m) != 1 {
			return nil, errors.New("native ACL expressions must be imported before editing Hysteria settings")
		}
		result = append(result, s)
	}
	return result, nil
}
