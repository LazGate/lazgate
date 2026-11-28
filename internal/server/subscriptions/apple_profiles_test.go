package subscriptions

import (
	"howett.net/plist"
	"laz/internal/server/common/model"
	"strings"
	"testing"
)

func TestAppleProfileExports(t *testing.T) {
	for _, certificate := range []bool{false, true} {
		st, c := exportFixture(t, model.ProtocolMasque, certificate)
		exporter := NewExporter(st)
		ids := map[string]bool{}
		for _, slug := range []string{"all", "blocked-tg", "blocked-social-ai"} {
			var previous string
			for run := 0; run < 2; run++ {
				result, err := exporter.Build(c.UserID, c.ID, "apple-relay", slug)
				if err != nil {
					t.Fatal(err)
				}
				var p map[string]any
				if _, err := plist.Unmarshal([]byte(result.Body), &p); err != nil {
					t.Fatal(err)
				}
				id := p["PayloadIdentifier"].(string)
				if run == 0 {
					if ids[id] {
						t.Fatal("profiles collide")
					}
					ids[id] = true
					previous = id
				} else if id != previous {
					t.Fatal("profile ID changed")
				}
				profile, err := st.GetClientProfile("apple-relay", slug)
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(p["PayloadDisplayName"].(string), profile.Name) {
					t.Fatal("missing routing profile name")
				}
				items := p["PayloadContent"].([]any)
				relay := items[len(items)-1].(map[string]any)
				if relay["UIToggleEnabled"] != true {
					t.Fatal("toggle missing")
				}
				if slug == "all" {
					if _, ok := relay["MatchDomains"]; ok {
						t.Fatal("All is restricted")
					}
				} else if len(relay["MatchDomains"].([]any)) == 0 {
					t.Fatal("missing domains")
				}
				if slug == "blocked-social-ai" && relay["MatchFQDNs"].([]any)[0] != "yt3.googleusercontent.com" {
					t.Fatal("exact match lost")
				}
				if certificate {
					cert := items[0].(map[string]any)
					endpoint := relay["Relays"].([]any)[0].(map[string]any)
					if endpoint["PayloadCertificateUUID"] != cert["PayloadUUID"] {
						t.Fatal("identity reference broken")
					}
				}
			}
		}
	}
}
