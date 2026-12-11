package client

import (
	"laz/internal/common/digest"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
)

// AuthStore declares the persistence operations required by this consumer.
type AuthStore interface {
	IssueRecoveryCode(util.UUID, digest.SHA256) error
	RecoverUserPassword(model.AuthSession, digest.SHA256, digest.SHA256, string) (model.AuthSession, error)
	RevokeAuthSessionsByIdentityID(util.UUID) error
	SetInitialUserPassword(model.AuthSession, string, digest.SHA256) (model.AuthSession, error)
	CreateAuthIdentity(model.AuthIdentity) (model.AuthIdentity, error)
	CreateAuthSession(model.AuthSession) (model.AuthSession, error)
	FindActiveUserIdentityByUserID(userID util.UUID) (model.AuthIdentity, error)
	GetAuthCredential(identityID util.UUID, credentialType model.AuthCredentialType) (model.AuthCredential, error)
	GetAuthIdentity(id util.UUID) (model.AuthIdentity, error)
	GetUser(id util.UUID) (model.User, error)
	SessionStreams() *sessionstreams.Registry
	UpdateAuthCredential(model.AuthCredential) (model.AuthCredential, error)
}
