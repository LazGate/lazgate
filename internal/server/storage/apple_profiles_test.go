package store

import (
	"laz/internal/server/common/model"
	"laz/internal/server/common/routing"
	"reflect"
	"testing"
)

func TestAppleRelayProfiles(t *testing.T) {
	st := openTargetSQLite(t)
	for _, slug := range []string{"all", "blocked-tg", "blocked-social-ai"} {
		source, err := st.GetClientProfile("happ", slug)
		if err != nil {
			t.Fatal(err)
		}
		profile, err := st.GetClientProfile("apple-relay", slug)
		if err != nil {
			t.Fatal(err)
		}
		if profile.ID == source.ID || profile.GroupID != source.GroupID {
			t.Fatal("profile must be independent within the same group")
		}
		domains, err := routing.AppleRelay(profile.Config)
		if err != nil {
			t.Fatal(err)
		}
		if slug == "all" && (len(domains.MatchDomains) != 0 || len(domains.ExcludedDomains) != 3) {
			t.Fatal("wrong All routing", domains)
		}
		if slug == "blocked-tg" && len(domains.MatchDomains) != 21 {
			t.Fatal("missing Telegram domains", domains)
		}
		if slug == "blocked-social-ai" && (len(domains.MatchDomains) != 81 || !reflect.DeepEqual(domains.MatchFQDNs, []string{"yt3.googleusercontent.com"})) {
			t.Fatal("wrong Social AI domains", domains)
		}
		for _, rule := range profile.Config.Rules {
			if rule.Match != model.MatchDomain && rule.Match != model.MatchSuffix {
				t.Fatal("non-domain Apple rule")
			}
		}
		original, err := st.GetClientProfile("happ", slug)
		if err != nil || !reflect.DeepEqual(source.Config, original.Config) {
			t.Fatal("source changed", err)
		}
	}
	if _, err := st.exec(`update client_profiles set name='Custom' where client='apple-relay' and slug='all'`); err != nil {
		t.Fatal(err)
	}
	if err := st.migrate(); err != nil {
		t.Fatal(err)
	}
	profile, err := st.GetClientProfile("apple-relay", "all")
	if err != nil || profile.Name != "Custom" {
		t.Fatal("custom profile overwritten", err)
	}
}
