package hysteriasettings

import (
	"gopkg.in/yaml.v3"
	hyconfig "laz/internal/common/protocol/hysteria/config"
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

func TestCascadeRulesOnlyAcrossEnableDisableAndUpdate(t *testing.T) {
	cfg := hyconfig.Defaults()
	cfg.ProtectInternal = false
	cfg.ACLRules = []string{"reject(192.0.2.0/24)"}
	current, err := cfg.Runtime(nil, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	policy := cascade.Policy{Default: cascade.Tunnel}
	for i := 0; i < 3; i++ {
		raw, err := yaml.Marshal(current)
		if err != nil {
			t.Fatal(err)
		}
		raw, err = CascadeConfiguration(raw, policy, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = yaml.Unmarshal(raw, &current); err != nil {
			t.Fatal(err)
		}
		acl := current["acl"].(map[string]any)
		if _, ok := acl["inline"]; ok {
			t.Fatal("inline emitted")
		}
		if len(acl["rules"].([]any)) != 2 {
			t.Fatal("rules duplicated or lost")
		}
		if err = hyconfig.StripCascade(current); err != nil {
			t.Fatal(err)
		}
		acl = current["acl"].(map[string]any)
		if _, ok := acl["inline"]; ok {
			t.Fatal("disable emitted inline")
		}
		ordinary, err := hyconfig.OrdinaryACL(acl)
		if err != nil || len(ordinary) != 1 || ordinary[0] != cfg.ACLRules[0] {
			t.Fatalf("ordinary rules lost: %v %v", ordinary, err)
		}
		current, err = cfg.Runtime(current, "example.com")
		if err != nil {
			t.Fatal(err)
		}
	}
}
