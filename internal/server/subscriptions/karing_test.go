package subscriptions

import (
	"encoding/hex"
	"encoding/json"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/server/common/model"
	"net/url"
	"reflect"
	"strings"
	"testing"
)

func TestKaringAWGImportCompatibility(t *testing.T) {
	for _, tc := range []struct {
		dns, allowed, want string
		keepalive          int
		ipv6               bool
	}{
		{"1.1.1.1", "0.0.0.0/0", "", 25, false}, {"1.1.1.1", "0.0.0.0/0", "", 0, false},
		{"10.8.1.1", "10.8.1.0/24", "private AWG DNS", 25, false}, {"fd00::1", "::/0", "private AWG DNS", 25, true},
	} {
		err := amneziaCompatibility("karing", model.AmneziaRepresentationSettings{DNS: tc.dns, AllowedIPs: tc.allowed, PersistentKeepalive: tc.keepalive, OutgoingIPv6: tc.ipv6})
		if tc.want == "" && err != nil || tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want)) {
			t.Fatalf("compatibility: %v", err)
		}
	}
	st, c := exportFixture(t, model.ProtocolAmneziaWG, false)
	e := NewExporter(st)
	catalog, err := e.Catalog(c.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range catalog {
		if r.Client == "karing" && r.UnavailableReason != "" {
			t.Fatal(r.UnavailableReason)
		}
	}
	for _, slug := range []string{"all", "blocked-tg", "blocked-social-ai"} {
		if _, err = e.Build(c.UserID, c.ID, "karing-config", slug); err != nil {
			t.Fatal(err)
		}
	}
}
func TestKaringOrderedGroupsAndRefresh(t *testing.T) {
	p := model.ClientProfile{Slug: "MiXeD+profile", Config: model.RoutingConfig{Version: 1, Default: model.RouteBlock, Rules: []model.RoutingRule{
		{Match: model.MatchDomain, Value: "exact.example", Action: model.RouteVPN},
		{Match: model.MatchSuffix, Value: "example", Action: model.RouteVPN},
		{Match: model.MatchIP, Value: "2001:db8::1", Action: model.RouteDirect},
		{Match: model.MatchCIDR, Value: "10.0.0.0/8", Action: model.RouteVPN},
	}}}
	groups, revision, err := karingGroups(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 4 || len(groups[0].source.Rules) != 2 || groups[1].source.Rules[0]["ip_cidr"][0] != "2001:db8::1/128" || groups[3].action != model.RouteBlock {
		t.Fatal("first-match order/action lost")
	}
	if !reflect.DeepEqual(groups[3].source.Rules, []map[string][]string{{"ip_cidr": {"0.0.0.0/0", "::/0"}}}) {
		t.Fatal("fallback lost")
	}
	var out Export
	out.Client = "karing"
	if err = renderKaring(&out, map[string]string{"type": "hysteria2"}, p); err != nil {
		t.Fatal(err)
	}
	token, _ := accesstoken.New()
	code := token.String()[:13]
	subscription := "https://example.test/prefix/s/1d0" + code + "/" + url.PathEscape(p.Slug)
	if err = out.BindSubscriptionURL(subscription); err != nil {
		t.Fatal(err)
	}
	var cfg karingConfig
	if err = json.Unmarshal([]byte(out.Body), &cfg); err != nil {
		t.Fatal(err)
	}
	for _, set := range cfg.Route.RuleSet {
		u, _ := url.Parse(set.URL)
		if set.URL != strings.ToLower(set.URL) || !strings.HasPrefix(u.Path, "/prefix/s/1d0"+hex.EncodeToString([]byte(code))+"/") {
			t.Fatal("URL cannot survive Karing lowercasing")
		}
		slug, _ := hex.DecodeString(strings.Split(u.Path, "/")[4])
		if string(slug) != p.Slug || u.Query().Get("revision") != revision {
			t.Fatal("profile or revision lost")
		}
	}
	_, stable, _ := karingGroups(p)
	if stable != revision {
		t.Fatal("unstable revision")
	}
	p.Config.Rules[0].Action = model.RouteBlock
	_, changed, _ := karingGroups(p)
	if changed == revision {
		t.Fatal("stale group names retained")
	}
}
func TestKaringRulesRejectStaleRevisionAndOwner(t *testing.T) {
	st, c := exportFixture(t, model.ProtocolAmneziaWG, false)
	e := NewExporter(st)
	p, err := st.GetClientProfile("karing", "blocked-tg")
	if err != nil {
		t.Fatal(err)
	}
	groups, rev, err := karingGroups(p)
	if err != nil {
		t.Fatal(err)
	}
	for i := range groups {
		b, err := e.KaringRuleSet(c.UserID, c.ID, p.Slug, rev, i)
		if err != nil || !json.Valid(b) {
			t.Fatal(err)
		}
	}
	for _, i := range []int{-1, len(groups)} {
		if _, err = e.KaringRuleSet(c.UserID, c.ID, p.Slug, rev, i); err == nil {
			t.Fatal("invalid index accepted")
		}
	}
	if _, err = e.KaringRuleSet(c.UserID, c.ID, p.Slug, "old", 0); err == nil {
		t.Fatal("stale revision accepted")
	}
	if _, err = e.KaringRuleSet(c.NodeID, c.ID, p.Slug, rev, 0); err == nil {
		t.Fatal("foreign owner accepted")
	}
}
