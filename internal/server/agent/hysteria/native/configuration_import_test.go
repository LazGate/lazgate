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
	if c.ListenPort != 8443 || c.QUIC.MaxIdleTimeout != "20s" || c.Obfs.Password != "secret" || c.Resolver.Addr != "1.1.1.1:853" || c.Outbounds[0].Mode != "4" || len(c.BlockedCountries) != 1 || len(c.ACLRules) != 1 || c.ProtectInternal {
		t.Fatalf("bad import: %+v", c)
	}
}
