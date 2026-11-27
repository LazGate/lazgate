package hysteriasettings

import (
	"gopkg.in/yaml.v3"
	"laz/internal/server/agent/common/cascade"
	"testing"
)

func TestCascadeConfigurationPreservesProtectionAndAddsOrderedRules(t *testing.T) {
	base := []byte("auth:\n  type: http\n  http:\n    url: http://127.0.0.1:9000/auth\nacl:\n  inline:\n    - reject(10.0.0.0/8)\n")
	p := cascade.Policy{Default: cascade.Tunnel, Rules: []cascade.Rule{{Kind: cascade.Domain, Values: []string{"*.RU"}, Action: cascade.Direct}, {Kind: cascade.Network, Values: []string{"2001:db8::/32"}, Action: cascade.Tunnel}}}
	raw, err := CascadeConfiguration(base, p, nil)
	if err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err = yaml.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if result["auth"].(map[string]any)["type"] != "http" {
		t.Fatal("authentication changed")
	}
	acl := result["acl"].(map[string]any)
	rules := acl["rules"].([]any)
	if len(rules) != 4 || rules[0].(map[string]any)["legacy"] != "reject(10.0.0.0/8)" || rules[1].(map[string]any)["match"] != `suffix("ru")` || rules[3].(map[string]any)["outbound"] != CascadeOutbound {
		t.Fatal(string(raw))
	}
	if _, exists := acl["inline"]; exists {
		t.Fatal("conflicting ACL representations")
	}
}
