package subscriptions

import (
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestNewHysteriaAdapters(t *testing.T) {
	st, c := exportFixture(t, model.ProtocolHysteria2, false)
	exporter := NewExporter(st)
	before, _ := st.GetHysteria2ConnectionMaterial(c.ID)
	for _, id := range []string{"hiddify-subscription", "sing-box-config", "v2box-subscription"} {
		for _, slug := range []string{"all", "blocked-tg", "blocked-social-ai"} {
			t.Run(id+"/"+slug, func(t *testing.T) {
				profile := slug
				if id != "sing-box-config" {
					profile = ""
				}
				out, err := exporter.Build(c.UserID, c.ID, id, profile)
				if err != nil {
					t.Fatal(err)
				}
				if out.Headers()["routing"] != "" {
					t.Fatal("Happ header leaked")
				}
				if id == "sing-box-config" {
					var config singBoxConfig
					if err = json.Unmarshal([]byte(out.Body), &config); err != nil {
						t.Fatal(err)
					}
					if config.Outbounds[0].Password != c.ID.String()+":"+before.Password || config.Outbounds[0].Server != "2001:db8::1" {
						t.Fatal("wire auth or IPv6 lost")
					}
					p, _ := st.GetClientProfile("sing-box", slug)
					if config.Route.Final != string(p.Config.Default) || len(config.Route.Rules) != 3+len(p.Config.Rules) {
						t.Fatal("routing lost")
					}
					for i, r := range p.Config.Rules {
						if !reflect.DeepEqual(config.Route.Rules[i+3], singBoxRoutingRule(r)) {
							t.Fatal("rule order changed")
						}
					}
					checkSingBox(t, out.Body)
				} else {
					uri, err := url.Parse(out.Body)
					if err != nil || uri.User.Username() != c.ID.String()+":"+before.Password {
						t.Fatal("URI credentials changed")
					}
					if _, err = exporter.Build(c.UserID, c.ID, id, slug); err == nil {
						t.Fatal("unmanaged subscription accepted profile")
					}
				}
			})
		}
	}
	after, _ := st.GetHysteria2ConnectionMaterial(c.ID)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("credentials mutated")
	}
}

func checkSingBox(t *testing.T, body string) {
	t.Helper()
	binary := os.Getenv("LAZ_TEST_SING_BOX")
	if binary == "" {
		return
	}
	path := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(binary, "check", "-c", path).CombinedOutput(); err != nil {
		t.Fatalf("sing-box check: %v: %s", err, out)
	}
}

func TestSingBoxOrderedRulesAndFallback(t *testing.T) {
	for _, fallback := range []model.RouteAction{model.RouteVPN, model.RouteDirect, model.RouteBlock} {
		rules := []model.RoutingRule{
			{Match: model.MatchDomain, Value: "exact.example", Action: model.RouteBlock},
			{Match: model.MatchSuffix, Value: "example", Action: model.RouteVPN},
			{Match: model.MatchIP, Value: "2001:db8::2", Action: model.RouteDirect},
			{Match: model.MatchCIDR, Value: "10.0.0.0/8", Action: model.RouteBlock},
		}
		p := model.ClientProfile{Config: model.RoutingConfig{Version: 1, Default: fallback, Rules: rules}}
		var out Export
		err := (singBoxAdapter{}).Build(&out, model.Hysteria2NodeConfig{EndpointHost: "vpn.example", EndpointPort: 443, ObfsEnabled: true, ObfsType: "salamander", ObfsPassword: "special +/?"}, util.New(), "password", p)
		if err != nil {
			t.Fatal(err)
		}
		var c singBoxConfig
		if err = json.Unmarshal([]byte(out.Body), &c); err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(c.Route.Rules[3].Domain, []string{"exact.example"}) || len(c.Route.Rules[3].DomainSuffix) != 0 || c.Route.Rules[3].Action != "reject" || c.Route.Rules[5].IPCIDR[0] != "2001:db8::2/128" {
			t.Fatal("match semantics changed")
		}
		if fallback == model.RouteBlock && c.Route.Rules[len(c.Route.Rules)-1].Action != "reject" {
			t.Fatal("blocking fallback lost")
		}
		if strings.Contains(out.Body, "insecure") || strings.Contains(out.Body, "up_mbps") {
			t.Fatal("unsafe TLS or server limits copied")
		}
		checkSingBox(t, out.Body)
	}
}

func TestSubscriptionImportURLs(t *testing.T) {
	subscription := "https://vpn.example/export/token?client=x&profile=telegram%20test&representation=y"
	for id, a := range clientAdapters {
		got := a.ImportURL(subscription)
		switch id {
		case "v2box-subscription":
			u, err := url.Parse(got)
			if err != nil || u.Scheme != "v2box" || u.Host != "install-sub" || u.Query().Get("url") != subscription {
				t.Fatal("nested URL corrupted")
			}
		case "hiddify-subscription":
			if strings.TrimPrefix(got, "hiddify://import/") != subscription {
				t.Fatal("nested URL corrupted")
			}
		case "sing-box-config":
			if got != "" {
				t.Fatal("invented deep link")
			}
		}
	}
}

func BenchmarkNewHysteriaSubscriptions(b *testing.B) {
	st, c := exportFixture(b, model.ProtocolHysteria2, false)
	for _, id := range []string{"hiddify-subscription", "sing-box-config", "v2box-subscription"} {
		profiles := []string{""}
		if id == "sing-box-config" {
			profiles = []string{"all", "blocked-tg", "blocked-social-ai"}
		}
		for _, p := range profiles {
			b.Run(id+"/"+p, func(b *testing.B) {
				b.ReportAllocs()
				e := NewExporter(st)
				for i := 0; i < b.N; i++ {
					if _, err := e.Build(c.UserID, c.ID, id, p); err != nil {
						b.Fatal(err)
					}
				}
			})
		}
	}
}

func TestHysteriaCatalogMatchesEveryAdapter(t *testing.T) {
	for _, obfs := range []string{"", "salamander", "gecko", "unknown"} {
		st, c := exportFixture(t, model.ProtocolHysteria2, false)
		node, err := st.GetHysteria2NodeConfig(c.NodeID)
		if err != nil {
			t.Fatal(err)
		}
		old := node.ConfigVersionMS
		node.ConfigVersionMS++
		node.ObfsEnabled = obfs != ""
		node.ObfsType = obfs
		node.ObfsPassword = "test"
		if err = st.UpdateHysteria2NodeConfig(node, old, nil); err != nil {
			t.Fatal(err)
		}
		e := NewExporter(st)
		catalog, _ := e.Catalog(c.NodeID)
		available := map[string]bool{}
		for _, r := range catalog {
			available[r.ID] = r.UnavailableReason == ""
			if r.Client == "v2box" && (r.ID != "v2box-config" || r.Name != "V2Box" || !r.Routing) {
				t.Fatal("V2Box must offer full JSON with routing")
			}
		}
		for id := range clientAdapters {
			if id == "v2box-subscription" {
				if available[id] {
					t.Fatal("legacy V2Box URI must not appear in the catalog")
				}
				continue // Legacy URL compatibility is covered by TestNewHysteriaAdapters.
			}
			_, err = e.Build(c.UserID, c.ID, id, "")
			if (err == nil) != available[id] {
				t.Fatalf("catalog/build mismatch: %s %s", id, obfs)
			}
		}
	}
}
