package subscriptions

import (
	"encoding/base64"
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"laz/internal/server/common/model"
	storage "laz/internal/server/storage"
)

func TestBuiltinRoutingProfiles(t *testing.T) {
	st, err := storage.OpenSQLite(t.TempDir() + "/profiles.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	for _, slug := range []string{"all", "blocked-tg", "blocked-social-ai"} {
		t.Run(slug, func(t *testing.T) {
			p, err := st.GetClientProfile("happ", slug)
			if err != nil {
				t.Fatal(err)
			}
			meta, err := HappProfileMeta(p)
			if err != nil {
				t.Fatal(err)
			}
			const prefix = "happ://routing/onadd/"
			if !meta.Found || !strings.HasPrefix(meta.Routing, prefix) {
				t.Fatalf("missing routing: %+v", meta)
			}
			raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(meta.Routing, prefix))
			if err != nil {
				t.Fatal(err)
			}
			var profile struct {
				GlobalProxy                                        string
				DirectIp, ProxySites, ProxyIp, BlockSites, BlockIp []string
			}
			if err := json.Unmarshal(raw, &profile); err != nil {
				t.Fatal(err)
			}
			want := "false"
			if slug == "all" {
				want = "true"
			}
			if profile.GlobalProxy != want {
				t.Fatalf("GlobalProxy = %q, want %q", profile.GlobalProxy, want)
			}
			for _, network := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "::1/128", "fc00::/7", "fe80::/10"} {
				if !slices.Contains(profile.DirectIp, network) {
					t.Fatalf("missing local network %s", network)
				}
			}
			if slug == "all" {
				if profile.ProxySites == nil || profile.ProxyIp == nil || len(profile.ProxySites)+len(profile.ProxyIp)+len(profile.BlockSites)+len(profile.BlockIp) != 0 {
					t.Fatalf("All must have empty rule lists: %s", raw)
				}
			} else if len(profile.ProxySites) == 0 || len(profile.ProxyIp) == 0 {
				t.Fatal("selective rules lost")
			}
		})
	}
}

func TestClientProfileStillUsesUniversalRoutingAdapter(t *testing.T) {
	st, err := storage.OpenSQLite(t.TempDir() + "/profiles.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.GetClientProfile("happ", "all")
	if err != nil {
		t.Fatal(err)
	}
	p.Config.Default = model.RouteBlock
	if _, err = HappProfileMeta(p); err == nil {
		t.Fatal("unsupported fallback silently applied")
	}
	p.Config.Default = model.RouteVPN
	p.Config.Rules = append(p.Config.Rules, model.RoutingRule{Match: model.MatchDomain, Value: "example.com", Action: model.RouteBlock})
	if _, err = HappProfileMeta(p); err == nil {
		t.Fatal("unsupported rule silently dropped")
	}
	p.Config.Rules[len(p.Config.Rules)-1].Action = model.RouteVPN
	meta, err := HappProfileMeta(p)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(meta.Routing, "happ://routing/onadd/"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "full:example.com") {
		t.Fatal("selected profile rules not rendered")
	}
}
