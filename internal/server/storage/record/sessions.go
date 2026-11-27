package record

import (
	"time"

	digest "laz/internal/common/digest"
	"laz/internal/common/util"
)

type AuthSession struct {
	ID                   util.UUID
	IdentityID           util.UUID
	UserID               util.UUID
	TokenHash            digest.SHA256
	RefreshTokenHash     digest.SHA256
	RefreshExpiresAt     time.Time
	RefreshAbsoluteUntil time.Time
	Status               string
	ExpiresAt            time.Time
	LastUsedAt           time.Time
	LastSeenAt           time.Time
	OnlineUntil          time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

type AuthRefreshToken struct {
	ID                util.UUID
	TokenHash         digest.SHA256
	SessionID         util.UUID
	IdentityID        util.UUID
	FamilyID          util.UUID
	Status            string
	ExpiresAt         time.Time
	AbsoluteExpiresAt time.Time
	RotatedAt         time.Time
	LastUsedAt        time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}
