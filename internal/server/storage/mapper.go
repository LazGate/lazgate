package store

import (
	"laz/internal/server/common/model"
	"laz/internal/server/storage/mapping"
	"laz/internal/server/storage/record"
)

var records mapping.Converter = &mapping.ConverterImpl{}

func userModel(v record.User) model.User { return records.UserModel(v) }

func issuedConfigModel(v record.IssuedConfig) model.IssuedConfig { return records.IssuedConfigModel(v) }

func configProfileModel(v record.ConfigProfile) model.ConfigProfile {
	return records.ConfigProfileModel(v)
}
func userPortalTokenRecord(v model.UserPortalToken) record.UserPortalToken {
	return records.UserPortalTokenRecord(v)
}
func userPortalTokenModel(v record.UserPortalToken) model.UserPortalToken {
	return records.UserPortalTokenModel(v)
}
func connectionSubscriptionTokenRecord(v model.ConnectionSubscriptionToken) record.ConnectionSubscriptionToken {
	return records.ConnectionSubscriptionTokenRecord(v)
}
func connectionSubscriptionTokenModel(v record.ConnectionSubscriptionToken) model.ConnectionSubscriptionToken {
	return records.ConnectionSubscriptionTokenModel(v)
}

func policyTagModel(v record.PolicyTag) model.PolicyTag { return records.PolicyTagModel(v) }

func userPolicyTagModel(v record.UserPolicyTag) model.UserPolicyTag {
	return records.UserPolicyTagModel(v)
}

func auditLogModel(v record.AuditLog) model.AuditLog { return records.AuditLogModel(v) }
