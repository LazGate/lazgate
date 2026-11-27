package record

import (
	"time"

	digest "laz/internal/common/digest"
	"laz/internal/common/util"
)

type AuthIdentity struct {
	ID                 util.UUID
	Kind               string
	Login              string
	DisplayName        string
	UserID             util.UUID
	Status             string
	MustChangePassword bool
	VerifiedAt         time.Time
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

type AuthCredential struct {
	ID             util.UUID
	IdentityID     util.UUID
	Type           string
	SecretHash     string
	FailedAttempts int
	LockedUntil    time.Time
	Status         string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type AuthRecoveryCode struct {
	ID         util.UUID
	IdentityID util.UUID
	CodeHash   digest.SHA256
	Status     string
	UsedAt     time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type AdminProfile struct {
	ID         util.UUID
	IdentityID util.UUID
	Role       string
	Status     string
	CreatedAt  time.Time
	UpdatedAt  time.Time
}
