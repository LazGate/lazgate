package store

import (
	"laz/internal/server/common/model"
	"testing"
)

func TestPreferencesArePersistentAndIsolated(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenSQLiteWithAuth(dir+"/main.db", dir+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "first"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindUser, Login: "second"})
	if err != nil {
		t.Fatal(err)
	}
	want := model.UserPreferences{Language: model.LanguageEnglish, Theme: model.ThemeDark}
	if err := s.SaveUserPreferences(a.ID, want); err != nil {
		t.Fatal(err)
	}
	p, err := s.GetUserPreferences(b.ID)
	if err != nil || p != model.DefaultUserPreferences() {
		t.Fatal(p, err)
	}
	if err := s.SaveUserPreferences(a.ID, model.UserPreferences{Language: "xx", Theme: model.ThemeSystem}); err == nil {
		t.Fatal("invalid language accepted")
	}
	for _, theme := range []model.Theme{"", "auto", "DARK"} {
		if err := s.SaveUserPreferences(a.ID, model.UserPreferences{Language: model.LanguageSystem, Theme: theme}); err == nil {
			t.Fatalf("invalid theme accepted: %q", theme)
		}
	}
	second, err := OpenSQLiteWithAuth(dir+"/main.db", dir+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	p, err = second.GetUserPreferences(a.ID)
	if err != nil || p != want {
		t.Fatal(p, err)
	}
	for _, theme := range []model.Theme{model.ThemeLight, model.ThemeDark, model.ThemeSystem} {
		want = model.UserPreferences{Language: model.LanguageSystem, Theme: theme}
		if err := s.SaveUserPreferences(a.ID, want); err != nil {
			t.Fatal(err)
		}
		if got, err := second.GetUserPreferences(a.ID); err != nil || got != want {
			t.Fatal(got, err)
		}
	}
}
