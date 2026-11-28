package store

import (
	"reflect"
	"testing"
)

func TestBuiltinClientProfiles(t *testing.T) { testBuiltinClientProfiles(t, openTargetSQLite(t)) }
func testBuiltinClientProfiles(t *testing.T, st *SQLStore) {
	t.Helper()
	for _, client := range []string{"happ", "sing-box", "v2box", "clash-mi", "karing", "apple-relay"} {
		profiles, err := st.ListClientProfiles(client)
		if err != nil || len(profiles) != 3 {
			t.Fatalf("%s profiles: %d %v", client, len(profiles), err)
		}
		for _, p := range profiles {
			actual, err := st.GetClientProfile(client, p.Slug)
			if err != nil {
				t.Fatal(err)
			}
			if err = actual.Config.Validate(); err != nil {
				t.Fatalf("%s/%s: %v", client, p.Slug, err)
			}
			source, err := st.GetClientProfile("happ", p.Slug)
			if err != nil {
				t.Fatal(err)
			}
			if p.GroupID != source.GroupID || (client != "happ" && p.ID == source.ID) {
				t.Fatal("invalid profile identity")
			}
			if client != "apple-relay" && !reflect.DeepEqual(actual.Config, source.Config) {
				t.Fatal("missing default routing rules")
			}
		}
	}
}

func TestReopenKeepsProfileEditsAndDeletions(t *testing.T) {
	path := t.TempDir() + "/main.db"
	st, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.exec(`update client_profiles set name='Custom' where client='clash-mi' and slug='all'`); err != nil {
		t.Fatal(err)
	}
	if _, err = st.exec(`delete from client_profiles where client='sing-box'`); err != nil {
		t.Fatal(err)
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p, err := st.GetClientProfile("clash-mi", "all")
	if err != nil || p.Name != "Custom" {
		t.Fatal("profile overwritten", err)
	}
	profiles, err := st.ListClientProfiles("sing-box")
	if err != nil || len(profiles) != 0 {
		t.Fatal("deleted profiles restored", err)
	}
}
