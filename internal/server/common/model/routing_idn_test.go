package model

import (
	"testing"
)

func TestRoutingIDNNormalization(t *testing.T) {
	original := RoutingConfig{Version: 1, Default: RouteDirect, Rules: []RoutingRule{{Match: MatchDomain, Value: "Пример.РФ.", Action: RouteVPN}, {Match: MatchSuffix, Value: "*.РФ", Action: RouteBlock}}}
	got, err := original.Normalized()
	if err != nil {
		t.Fatal(err)
	}
	if got.Rules[0].Value != "xn--e1afmkfd.xn--p1ai" || got.Rules[1].Value != "xn--p1ai" || got.Rules[1].Action != RouteBlock {
		t.Fatal(got)
	}
	if original.Rules[0].Value != "Пример.РФ." {
		t.Fatal("mutated caller")
	}
	for _, value := range []string{"*.example.com", "a..b", "https://example.com", "127.0.0.1"} {
		original.Rules[0].Value = value
		if original.Validate() == nil {
			t.Fatal("accepted exact domain", value)
		}
	}
}
