package native

import (
	"encoding/json"
	"testing"
)

func TestImportPreservesNondefaultSettings(t *testing.T) {
	var raw map[string]any
	if err := json.Unmarshal([]byte(`{"listen":":8443","quic":{"maxIdleTimeout":"20s"},"bandwidth":{"up":"200 mbps","down":"200 mbps"},"obfs":{"type":"salamander","salamander":{"password":"secret"}},"resolver":{"type":"tls","tls":{"addr":"1.1.1.1:853","sni":"cloudflare-dns.com","timeout":"10s"}},"acl":{"inline":["reject(geoip:ir)","reject(geosite:ir)"]},"outbounds":[{"name":"v4","type":"direct","direct":{"mode":4,"bindDevice":"eth0"}}]}`), &raw); err != nil {
		t.Fatal(err)
	}
	c, err := settingsFromRuntime(raw)
	if err != nil {
		t.Fatal(err)
	}
	if c.ListenPort != 8443 || c.QUIC.MaxIdleTimeout != "20s" || c.Obfs.Password != "secret" || c.Resolver.Addr != "1.1.1.1:853" || c.Outbounds[0].Mode != "4" || len(c.BlockedCountries) != 0 || len(c.ACLRules) != 2 || c.ProtectInternal {
		t.Fatalf("bad import: %+v", c)
	}
}

func TestImportRulesPreservesOrder(t *testing.T) {
	for _, source := range []string{
		`{"inline":["direct(allowed.example)","reject(geoip:ir)","reject(all)"]}`,
		`{"rules":[{"legacy":"direct(allowed.example)"},{"legacy":"reject(geoip:ir)"},{"legacy":"reject(all)"}]}`,
	} {
		var acl map[string]any
		if err := json.Unmarshal([]byte(source), &acl); err != nil {
			t.Fatal(err)
		}
		c, err := settingsFromRuntime(map[string]any{"acl": acl})
		if err != nil {
			t.Fatal(err)
		}
		if len(c.BlockedCountries) != 0 || len(c.ACLRules) != 3 || c.ACLRules[0] != "direct(allowed.example)" || c.ACLRules[1] != "reject(geoip:ir)" || c.ACLRules[2] != "reject(all)" {
			t.Fatal("ACL reordered during import")
		}
		rendered, err := c.Runtime(nil, "example.com")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := rendered["acl"].(map[string]any)["inline"]; ok {
			t.Fatal("generated inline")
		}
	}
}
