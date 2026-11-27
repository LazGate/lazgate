package client

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
)

// AuthStore declares the persistence operations required by this consumer.
type AuthStore interface {
	ListAuthRecoveryCodes(util.UUID) []model.AuthRecoveryCode
	MarkAuthRecoveryCodeUsed(util.UUID) (model.AuthRecoveryCode, error)
	RevokeAuthSessionsByIdentityID(util.UUID) error
	CreateAuthCredential(model.AuthCredential) (model.AuthCredential, error)
	CreateAuthIdentity(model.AuthIdentity) (model.AuthIdentity, error)
	CreateAuthSession(model.AuthSession) (model.AuthSession, error)
	FindActiveUserIdentityByUserID(userID util.UUID) (model.AuthIdentity, error)
	GetAuthCredential(identityID util.UUID, credentialType model.AuthCredentialType) (model.AuthCredential, error)
	GetAuthIdentity(id util.UUID) (model.AuthIdentity, error)
	GetUser(id util.UUID) (model.User, error)
	SessionStreams() *sessionstreams.Registry
	UpdateAuthCredential(model.AuthCredential) (model.AuthCredential, error)
}
