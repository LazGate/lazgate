package native

import (
	"gopkg.in/yaml.v3"
	hyconfig "laz/internal/common/protocol/hysteria/config"
	"reflect"
	"testing"
)

func TestRenderPreservesCascadeAndLatestOrdinarySettings(t *testing.T) {
	raw := []byte("auth:\n  type: http\n  http:\n    url: http://localhost/auth\nacl:\n  rules:\n    - legacy: reject(10.0.0.0/8)\n    - outbound: lazgate-cascade\n      match: suffix(\"example.org\")\n    - outbound: direct\noutbounds:\n  - name: lazgate-cascade\n    type: hysteria2\n")
	doc, err := DecodeConfiguration(raw)
	if err != nil {
		t.Fatal(err)
	}
	before, err := hyconfig.ReadCascade(doc.values)
	if err != nil {
		t.Fatal(err)
	}
	cfg := hyconfig.Defaults()
	cfg.ProtectInternal = false
	cfg.ACLRules = []string{"reject(192.0.2.0/24)"}
	for i := 0; i < 2; i++ {
		rendered, err := doc.Render(cfg, "vpn.example.com", false)
		if err != nil {
			t.Fatal(err)
		}
		var values map[string]any
		if err = yaml.Unmarshal(rendered, &values); err != nil {
			t.Fatal(err)
		}
		after, err := hyconfig.ReadCascade(values)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatalf("cascade changed: %s %v", rendered, err)
		}
		if err = hyconfig.StripCascade(values); err != nil {
			t.Fatal(err)
		}
		entries, err := hyconfig.OrdinaryACL(values["acl"].(map[string]any))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, entry := range entries {
			if entry == "reject(192.0.2.0/24)" {
				found = true
			}
			if entry == "reject(10.0.0.0/8)" {
				t.Fatal("old ordinary ACL resurrected")
			}
		}
		if !found {
			t.Fatalf("latest settings lost: %s", rendered)
		}
		original, _ := hyconfig.ReadCascade(doc.values)
		if !reflect.DeepEqual(original, before) {
			t.Fatal("render mutated original document")
		}
	}
}
