package admin

import (
	"laz/internal/common/digest"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// InviteStore declares the persistence operations required by this consumer.
type InviteStore interface {
	CreateAdminInvite(model.AdminInvite) (model.AdminInvite, error)
	CreateAdminProfile(model.AdminProfile) (model.AdminProfile, error)
	CreateAuthCredential(model.AuthCredential) (model.AuthCredential, error)
	CreateAuthIdentity(model.AuthIdentity) (model.AuthIdentity, error)
	FindActiveAdminIdentityByLogin(login string) (model.AuthIdentity, error)
	GetAdminInviteByTokenHash(tokenHash digest.SHA256) (model.AdminInvite, error)
	MarkAdminInviteUsed(inviteID util.UUID, identityID util.UUID) (model.AdminInvite, error)
}
