package model

import (
	"time"

	digest "laz/internal/common/digest"
	"laz/internal/common/util"
)

type AdminRole string

type AdminInviteStatus string

const (
	AdminRoleOwner  AdminRole = "owner"
	AdminRoleAdmin  AdminRole = "admin"
	AdminRoleViewer AdminRole = "viewer"
)

const (
	AdminInviteStatusActive  AdminInviteStatus = "active"
	AdminInviteStatusUsed    AdminInviteStatus = "used"
	AdminInviteStatusRevoked AdminInviteStatus = "revoked"
)

type AdminInvite struct {
	ID                     util.UUID
	TokenHash              digest.SHA256
	CodeHash               digest.SHA256
	Role                   AdminRole
	Status                 AdminInviteStatus
	ExpiresAt              time.Time
	InvitedByIdentityID    util.UUID
	InvitedByLoginSnapshot string
	UsedByIdentityID       util.UUID
	UsedByLogin            string
	UsedByDisplayName      string
	UsedAt                 time.Time
	RevokedAt              time.Time
	Note                   string
	CreatedAt              time.Time
	UpdatedAt              time.Time
}

type AdminProfile struct {
	ID         util.UUID
	IdentityID util.UUID
	Role       AdminRole
	Status     Status
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type AdminIdentityProfile struct {
	Identity    AuthIdentity
	Profile     AdminProfile
	LastSeenAt  time.Time
	OnlineUntil time.Time
	Online      bool
}
