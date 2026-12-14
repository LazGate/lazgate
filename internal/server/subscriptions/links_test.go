package subscriptions

import (
	"net/url"
	"strings"
	"testing"
)

func TestSubscriptionLinkV1(t *testing.T) {
	const code = "Az_987654321-"
	for id, letter := range map[string]string{"happ-subscription": "a", "hiddify-subscription": "b", "hiddify-awg": "b", "clash-mi-config": "c", "karing-config": "d", "sing-box-config": "e", "v2box-config": "f"} {
		e := Export{Representation: Representation{ID: id}}
		for protocol, digit := range map[string]string{"": "0", "hysteria2": "1", "amneziawg": "2", "hysteria2+amneziawg": "3"} {
			for _, profile := range []string{"", "all", "blocked-tg", "Тест +?#%"} {
				if letter == "b" && profile != "" && profile != "all" {
					continue
				}
				path, err := e.SubscriptionPath(code, protocol, profile)
				slug := profile
				if slug == "" {
					slug = "all"
				}
				want := "/s/1" + letter + digit + code + "/" + url.PathEscape(slug)
				if letter == "c" {
					want += "?overwrite=false"
				}
				if err != nil || path != want {
					t.Fatalf("%s: %s, %v", id, path, err)
				}
				u, err := url.Parse(path)
				if err != nil {
					t.Fatal(err)
				}
				parsed, ok := ParseLink(u.Path)
				if letter == "b" {
					slug = ""
				}
				if !ok || parsed != (Link{Code: code, Protocol: protocol, Representation: GroupRepresentationID(id), Profile: slug}) {
					t.Fatalf("invalid round trip for %s", path)
				}
			}
		}
	}
	for _, part := range []string{"2a0" + code + "/all", "1g0" + code + "/all", "1a4" + code + "/all", "1b0" + code + "/blocked-tg", "1a0" + code, "1a0" + code + "/", "1a0" + code + "/..", "1a0" + code + "/all/x", "1a0" + strings.Repeat("x", 43) + "/all", "1d0" + code + "/all/lazgate-x.json"} {
		if _, ok := ParseLink("/s/" + part); ok {
			t.Errorf("accepted invalid path %q", part)
		}
	}
}
