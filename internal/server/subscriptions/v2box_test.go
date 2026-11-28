package subscriptions

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func decodeV2Box(t testing.TB, out Export) xrayConfig {
	t.Helper()
	var configs []xrayConfig
	if err := json.Unmarshal([]byte(out.Body), &configs); err != nil || len(configs) != 1 {
		t.Fatal("invalid Xray subscription", err)
	}
	if out.Kind != model.ConfigXrayJSON || out.ContentType != "application/json" || out.FileExtension() != "json" {
		t.Fatal("incorrect format contract")
	}
	return configs[0]
}
func checkXray(t *testing.T, c xrayConfig) {
	t.Helper()
	binary := os.Getenv("LAZ_TEST_XRAY")
	if binary == "" {
		return
	}
	body, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command(binary, "run", "-test", "-c", path).CombinedOutput(); err != nil {
		t.Fatalf("Xray validation: %v\n%s", err, output)
	}
}
func TestV2BoxProfiles(t *testing.T) {
	st, c := exportFixture(t, model.ProtocolHysteria2, false)
	before, err := st.GetHysteria2ConnectionMaterial(c.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{"all", "blocked-tg", "blocked-social-ai"} {
		t.Run(slug, func(t *testing.T) {
			out, err := NewExporter(st).Build(c.UserID, c.ID, "v2box-config", slug)
			if err != nil {
				t.Fatal(err)
			}
			config := decodeV2Box(t, out)
			p, err := st.GetClientProfile("v2box", slug)
			if err != nil {
				t.Fatal(err)
			}
			if config.Outbounds[0].StreamSettings.Hysteria.Auth != c.ID.String()+":"+before.Password {
				t.Fatal("wire auth changed")
			}
			if config.Outbounds[0].Protocol != "hysteria" || config.Outbounds[0].StreamSettings.Hysteria.Version != 2 {
				t.Fatal("incorrect HY2 protocol")
			}
			if len(config.Routing.Rules) != len(p.Config.Rules)+4 || config.Routing.DomainStrategy != "IPOnDemand" {
				t.Fatal("rule loss")
			}
			for i, r := range p.Config.Rules {
				if !reflect.DeepEqual(config.Routing.Rules[i+3], xrayRoutingRule(r)) {
					t.Fatal("rule order changed")
				}
			}
			if config.Routing.Rules[len(config.Routing.Rules)-1].OutboundTag != string(p.Config.Default) {
				t.Fatal("fallback lost")
			}
			if out.Headers()["routing"] != "" || out.Headers()["profile-title"] == "" {
				t.Fatal("incorrect headers")
			}
			checkXray(t, config)
		})
	}
	after, _ := st.GetHysteria2ConnectionMaterial(c.ID)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("credentials mutated")
	}
}
func TestV2BoxOrderedRulesAndFallback(t *testing.T) {
	for _, fallback := range []model.RouteAction{model.RouteVPN, model.RouteDirect, model.RouteBlock} {
		p := model.ClientProfile{Config: model.RoutingConfig{Version: 1, Default: fallback, Rules: []model.RoutingRule{
			{Match: model.MatchIP, Value: "2001:db8::1", Action: model.RouteBlock},
			{Match: model.MatchDomain, Value: "exact.example", Action: model.RouteDirect},
			{Match: model.MatchSuffix, Value: "example", Action: model.RouteVPN},
		}}}
		out := Export{Representation: Representation{Kind: model.ConfigXrayJSON}}
		if err := (v2boxJSONAdapter{}).Build(&out, model.Hysteria2NodeConfig{EndpointHost: "vpn.example", EndpointPort: 443, ObfsEnabled: true, ObfsType: "salamander", ObfsPassword: "obfs +?"}, util.New(), "pass +/@", p); err != nil {
			t.Fatal(err)
		}
		config := decodeV2Box(t, out)
		if config.Routing.Rules[3].IP[0] != "2001:db8::1" || config.Routing.Rules[4].Domain[0] != "full:exact.example" || config.Routing.Rules[5].Domain[0] != "domain:example" {
			t.Fatal("match semantics lost")
		}
		if config.Outbounds[0].StreamSettings.FinalMask.UDP[0].Settings.Password != "obfs +?" || config.Outbounds[0].StreamSettings.TLS.AllowInsecure || strings.Contains(out.Body, "mbps") {
			t.Fatal("unsafe transport")
		}
		checkXray(t, config)
	}
}
func BenchmarkV2BoxJSON(b *testing.B) {
	st, c := exportFixture(b, model.ProtocolHysteria2, false)
	for _, slug := range []string{"all", "blocked-tg", "blocked-social-ai"} {
		b.Run(slug, func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				if _, err := NewExporter(st).Build(c.UserID, c.ID, "v2box-config", slug); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
