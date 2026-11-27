package model

type Language string

const (
	LanguageSystem  Language = "system"
	LanguageRussian Language = "ru"
	LanguageEnglish Language = "en"
)

func (l Language) Valid() bool {
	return l == LanguageSystem || l == LanguageRussian || l == LanguageEnglish
}

type Theme string

const (
	ThemeSystem Theme = "system"
	ThemeLight  Theme = "light"
	ThemeDark   Theme = "dark"
)

func (t Theme) Valid() bool { return t == ThemeSystem || t == ThemeLight || t == ThemeDark }

type UserPreferences struct {
	Language Language `json:"language"`
	Theme    Theme    `json:"theme"`
}

func DefaultUserPreferences() UserPreferences {
	return UserPreferences{Language: LanguageSystem, Theme: ThemeSystem}
}
