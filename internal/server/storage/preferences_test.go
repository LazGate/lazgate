package store

import (
	"laz/internal/common/persistence"
	commonmigrations "laz/internal/common/persistence/migrations"
	"laz/internal/server/common/model"
	"testing"
	"testing/fstest"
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

func TestPreferencesMigrationPreservesExistingLanguage(t *testing.T) {
	db, err := openSQLiteDB(t.TempDir() + "/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	old := fstest.MapFS{}
	for _, name := range []string{"00001_auth_schema.sql", "00002_user_preferences.sql"} {
		path := authMigrationDir + "/" + name
		data, err := authMigrationFS.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		old[path] = &fstest.MapFile{Data: data}
	}
	if err := commonmigrations.Apply(db, old, authMigrationDir, persistence.DialectSQLite); err != nil {
		t.Fatal(err)
	}
	s := &SQLStore{authDB: db, dialect: persistence.DialectSQLite, rebinder: func(query string) string { return query }}
	identity, err := s.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "existing"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.authExec(`insert into user_preferences(identity_id, language) values (?, 'en')`, identity.ID); err != nil {
		t.Fatal(err)
	}
	if err := applyAuthMigrations(db, persistence.DialectSQLite); err != nil {
		t.Fatal(err)
	}
	want := model.UserPreferences{Language: model.LanguageEnglish, Theme: model.ThemeSystem}
	if got, err := s.GetUserPreferences(identity.ID); err != nil || got != want {
		t.Fatal(got, err)
	}
	for _, statement := range []string{
		`update user_preferences set language = 'xx'`,
		`update user_preferences set theme = 'auto'`,
		`update user_preferences set theme = NULL`,
	} {
		if _, err := db.Exec(statement); err == nil {
			t.Fatalf("database accepted invalid preferences: %s", statement)
		}
	}
	if _, err := s.authExec(`delete from auth_identities where id = ?`, identity.ID); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.QueryRow(`select count(*) from user_preferences`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("preferences were not deleted with identity: count=%d err=%v", count, err)
	}
	identity, err = s.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindUser, Login: "new"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.authExec(`insert into user_preferences(identity_id) values (?)`, identity.ID); err != nil {
		t.Fatal(err)
	}
	if got, err := s.GetUserPreferences(identity.ID); err != nil || got != model.DefaultUserPreferences() {
		t.Fatal(got, err)
	}
}
