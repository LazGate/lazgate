package web

import "laz/internal/server/common/model"

// goverter:converter
// goverter:output:file ./converter_gen.go
// goverter:skipCopySameType
//
//go:generate go run github.com/jmattheis/goverter/cmd/goverter gen -build-tags '' .
type Converter interface {
	// goverter:map HeaderProtectionKey HeaderProtectionKeySet | HeaderProtectionConfigured
	// goverter:map TimingsJSON Timings | AmneziaTimings
	// goverter:map BlockedCountriesJSON BlockedCountries | AmneziaCountries
	ToAmneziaSettings(model.AmneziaWGNodeConfig) AmneziaSettings
	// goverter:ignoreMissing
	ToUser(model.User) User
	ToUsers([]model.User) []User
	// goverter:ignoreMissing
	ToNode(model.Node) Node
	// goverter:ignoreMissing
	ToConnection(model.Connection) Connection
	// goverter:ignoreMissing
	ToIssuedConfig(model.IssuedConfig) IssuedConfig
	ToIssuedConfigs([]model.IssuedConfig) []IssuedConfig
	// goverter:ignoreMissing
	ToConfigProfile(model.ConfigProfile) ConfigProfile
	ToConfigProfiles([]model.ConfigProfile) []ConfigProfile
	// goverter:ignoreMissing
	ToUserPortalToken(model.UserPortalToken) UserPortalToken
	ToUserPortalTokens([]model.UserPortalToken) []UserPortalToken
	// goverter:ignoreMissing
	ToAuditLog(model.AuditLog) AuditLog
	ToAuditLogs([]model.AuditLog) []AuditLog
}
