package routing

import (
	"laz/internal/server/common/model"
	"reflect"
	"testing"
)

func TestAppleDomains(t *testing.T) {
	config := model.RoutingConfig{Version: 1, Default: model.RouteDirect, Rules: []model.RoutingRule{
		{Match: model.MatchDomain, Value: "private.example.com", Action: model.RouteDirect},
		{Match: model.MatchSuffix, Value: "example.com", Action: model.RouteVPN},
		{Match: model.MatchDomain, Value: "exact.test", Action: model.RouteVPN},
	}}
	got, err := AppleRelay(config)
	want := AppleDomains{MatchDomains: []string{"example.com"}, MatchFQDNs: []string{"exact.test"}, ExcludedFQDNs: []string{"private.example.com"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, %v", got, err)
	}
	config.Rules[0], config.Rules[1] = config.Rules[1], config.Rules[0]
	if _, err := AppleRelay(config); err == nil {
		t.Fatal("incompatible rule order accepted")
	}
}

func TestAppleRejectsUnsupportedRules(t *testing.T) {
	for _, config := range []model.RoutingConfig{
		{Version: 1, Default: model.RouteDirect},
		{Version: 1, Default: model.RouteBlock},
		{Version: 1, Default: model.RouteVPN, Rules: []model.RoutingRule{{Match: model.MatchCIDR, Value: "10.0.0.0/8", Action: model.RouteDirect}}},
		{Version: 1, Default: model.RouteVPN, Rules: []model.RoutingRule{{Match: model.MatchDomain, Value: "example.com", Action: model.RouteBlock}}},
	} {
		if _, err := AppleRelay(config); err == nil {
			t.Fatalf("unsupported config accepted: %+v", config)
		}
	}
}

func TestAppleIDNOverlap(t *testing.T) {
	config := model.RoutingConfig{Version: 1, Default: model.RouteDirect, Rules: []model.RoutingRule{
		{Match: model.MatchDomain, Value: "пример.рф", Action: model.RouteVPN},
		{Match: model.MatchSuffix, Value: "xn--p1ai", Action: model.RouteDirect},
	}}
	if _, err := AppleRelay(config); err == nil {
		t.Fatal("Unicode/Punycode overlap bypassed rule order check")
	}
	config.Rules = config.Rules[:1]
	got, err := AppleRelay(config)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.MatchFQDNs) != 1 || got.MatchFQDNs[0] != "xn--e1afmkfd.xn--p1ai" {
		t.Fatal(got)
	}
}
