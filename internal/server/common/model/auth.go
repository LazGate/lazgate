package model

import (
	"time"

	"laz/internal/common/util"
)

type AuthIdentityKind string

const (
	AuthIdentityKindAdmin AuthIdentityKind = "admin"
	AuthIdentityKindUser  AuthIdentityKind = "user"
)

type AuthCredentialType string

const (
	AuthCredentialTypePassword AuthCredentialType = "password"
)

type AuthIdentity struct {
	ID                 util.UUID
	Kind               AuthIdentityKind
	Login              string
	DisplayName        string
	UserID             util.UUID
	Status             Status
	MustChangePassword bool
	VerifiedAt         time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type AuthCredential struct {
	ID             util.UUID
	IdentityID     util.UUID
	Type           AuthCredentialType
	SecretHash     string
	FailedAttempts int
	LockedUntil    time.Time
	Status         Status
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
