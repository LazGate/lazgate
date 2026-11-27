package model

import "testing"

func TestUserPreferencesEnumsAndDefaults(t *testing.T) {
	if got := DefaultUserPreferences(); got.Language != LanguageSystem || got.Theme != ThemeSystem {
		t.Fatalf("unexpected defaults: %+v", got)
	}
	for _, value := range []Language{LanguageRussian, LanguageEnglish, LanguageSystem} {
		if !value.Valid() {
			t.Errorf("valid language rejected: %q", value)
		}
	}
	for _, value := range []Theme{ThemeLight, ThemeDark, ThemeSystem} {
		if !value.Valid() {
			t.Errorf("valid theme rejected: %q", value)
		}
	}
	for _, value := range []string{"", "auto", "SYSTEM", " system ", "xx"} {
		if Language(value).Valid() || Theme(value).Valid() {
			t.Errorf("invalid preference accepted: %q", value)
		}
	}
}
