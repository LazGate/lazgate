package admin

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// AdministratorStore declares the persistence operations required by this consumer.
type AdministratorStore interface {
	LockAdminAuth() func()
	GetAdminProfile(identityID util.UUID) (model.AdminProfile, error)
	GetAuthIdentity(id util.UUID) (model.AuthIdentity, error)
	ListAdminIdentityProfiles() []model.AdminIdentityProfile
	RevokeAuthSessionsByIdentityID(identityID util.UUID) error
	UpdateAdminProfile(model.AdminProfile) (model.AdminProfile, error)
	UpdateAuthIdentity(model.AuthIdentity) (model.AuthIdentity, error)
}

type PasswordChangeStore interface {
	PasswordResetStore
	GetAuthCredential(util.UUID, model.AuthCredentialType) (model.AuthCredential, error)
}

// PasswordResetStore is shared by the administrator UI and local console reset.
type PasswordResetStore interface {
	LockAdminAuth() func()
	SetAdminPassword(util.UUID, string, bool, util.UUID) error
}
