package mapping

import (
	"laz/internal/server/common/model"
	"laz/internal/server/storage/record"
)

//go:generate go run github.com/jmattheis/goverter/cmd/goverter gen -build-tags '' .

// goverter:converter
// goverter:output:file ./converter_gen.go
// goverter:skipCopySameType
type Converter interface {
	// goverter:useUnderlyingTypeMethods
	UserModel(record.User) model.User
	// goverter:useUnderlyingTypeMethods
	IssuedConfigModel(record.IssuedConfig) model.IssuedConfig
	// goverter:useUnderlyingTypeMethods
	ConfigProfileModel(record.ConfigProfile) model.ConfigProfile
	// goverter:useUnderlyingTypeMethods
	// goverter:ignore TokenEncrypted
	UserPortalTokenRecord(model.UserPortalToken) record.UserPortalToken
	// goverter:useUnderlyingTypeMethods
	// goverter:ignore Token
	UserPortalTokenModel(record.UserPortalToken) model.UserPortalToken
	// goverter:useUnderlyingTypeMethods
	// goverter:ignore TokenEncrypted
	ConnectionSubscriptionTokenRecord(model.ConnectionSubscriptionToken) record.ConnectionSubscriptionToken
	// goverter:useUnderlyingTypeMethods
	// goverter:ignore Token
	ConnectionSubscriptionTokenModel(record.ConnectionSubscriptionToken) model.ConnectionSubscriptionToken

	// goverter:useUnderlyingTypeMethods
	PolicyTagModel(record.PolicyTag) model.PolicyTag
	// goverter:useUnderlyingTypeMethods
	UserPolicyTagModel(record.UserPolicyTag) model.UserPolicyTag
	// goverter:useUnderlyingTypeMethods
	AuditLogModel(record.AuditLog) model.AuditLog
}
