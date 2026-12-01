package subscriptions

import (
	"encoding/json"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"reflect"
	"strings"
	"testing"
)

func TestIDNExportEquivalence(t *testing.T) {
	id := util.New()
	unicodeNode := model.Hysteria2NodeConfig{EndpointHost: "Пример.РФ.", EndpointPort: 443}
	asciiNode := unicodeNode
	asciiNode.EndpointHost = "xn--e1afmkfd.xn--p1ai"
	unicodeProfile := model.ClientProfile{Name: "test", Config: model.RoutingConfig{Version: 1, Default: model.RouteVPN, Rules: []model.RoutingRule{{Match: model.MatchDomain, Value: "bücher.example", Action: model.RouteDirect}, {Match: model.MatchSuffix, Value: "*.РФ", Action: model.RouteBlock}}}}
	asciiProfile := unicodeProfile
	var err error
	asciiProfile.Config, err = unicodeProfile.Config.Normalized()
	if err != nil {
		t.Fatal(err)
	}
	for name, a := range map[string]hysteriaAdapter{"sing-box": singBoxAdapter{}, "mihomo": mihomoAdapter{}, "v2box": v2boxJSONAdapter{}, "karing": karingAdapter{}} {
		t.Run(name, func(t *testing.T) {
			var u, p Export
			if err := a.Build(&u, unicodeNode, id, "fixture-password", unicodeProfile); err != nil {
				t.Fatal(err)
			}
			if err := a.Build(&p, asciiNode, id, "fixture-password", asciiProfile); err != nil {
				t.Fatal(err)
			}
			if u.Body != p.Body || !strings.Contains(u.Body, asciiNode.EndpointHost) {
				t.Fatal("Unicode and ASCII exports differ")
			}
		})
	}
	u, err := URI(unicodeNode, id, "fixture-password", "test")
	if err != nil {
		t.Fatal(err)
	}
	p, err := URI(asciiNode, id, "fixture-password", "test")
	if err != nil || u != p {
		t.Fatal("URI differs", err)
	}
	ug, ur, err := karingGroups(unicodeProfile)
	if err != nil {
		t.Fatal(err)
	}
	pg, pr, err := karingGroups(asciiProfile)
	if err != nil || ur != pr || !reflect.DeepEqual(ug, pg) {
		t.Fatal("Karing rules/revision differ")
	}
	// Happ's required network exceptions precede domain rules.
	happ := model.ClientProfile{Name: "test", Config: model.RoutingConfig{Version: 1, Default: model.RouteDirect}}
	for _, value := range happLocalExceptions {
		kind := model.MatchCIDR
		if !strings.Contains(value, "/") {
			kind = model.MatchIP
		}
		happ.Config.Rules = append(happ.Config.Rules, model.RoutingRule{Match: kind, Value: value, Action: model.RouteDirect})
	}
	happ.Config.Rules = append(happ.Config.Rules, model.RoutingRule{Match: model.MatchSuffix, Value: "*.РФ", Action: model.RouteVPN})
	raw, err := happConfig(happ)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if json.Unmarshal([]byte(raw), &doc) != nil {
		t.Fatal("invalid JSON")
	}
	if !strings.Contains(raw, "domain:xn--p1ai") {
		t.Fatal("Happ IDN missing")
	}
	if unicodeProfile.Config.Rules[0].Value != "bücher.example" {
		t.Fatal("export mutated profile")
	}
}
