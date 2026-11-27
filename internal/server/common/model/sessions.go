package model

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
	Status               Status
	ExpiresAt            time.Time
	LastUsedAt           time.Time
	LastSeenAt           time.Time
	OnlineUntil          time.Time
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// SessionExpiresAt is the refresh deadline capped by the absolute lifetime.
// Sessions without refresh credentials use their own access expiry.
func (s AuthSession) SessionExpiresAt() time.Time {
	deadline := s.RefreshExpiresAt
	if deadline.IsZero() {
		deadline = s.ExpiresAt
	}
	if !s.RefreshAbsoluteUntil.IsZero() && (deadline.IsZero() || s.RefreshAbsoluteUntil.Before(deadline)) {
		deadline = s.RefreshAbsoluteUntil
	}
	return deadline
}

type AuthRefreshTokenStatus string

const (
	AuthRefreshTokenStatusActive  AuthRefreshTokenStatus = "active"
	AuthRefreshTokenStatusRotated AuthRefreshTokenStatus = "rotated"
	AuthRefreshTokenStatusRevoked AuthRefreshTokenStatus = "revoked"
	AuthRefreshTokenStatusReused  AuthRefreshTokenStatus = "reused"
)

type AuthRefreshToken struct {
	ID                util.UUID
	TokenHash         digest.SHA256
	SessionID         util.UUID
	IdentityID        util.UUID
	FamilyID          util.UUID
	Status            AuthRefreshTokenStatus
	ExpiresAt         time.Time
	AbsoluteExpiresAt time.Time
	RotatedAt         time.Time
	LastUsedAt        time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

type RefreshTokenRotation struct {
	Session           AuthSession
	RefreshToken      AuthRefreshToken
	GraceRefreshToken AuthRefreshToken
	Grace             bool
}

type SessionView struct {
	ID        util.UUID
	UserID    util.UUID
	Status    Status
	ExpiresAt time.Time
	CreatedAt time.Time
	UpdatedAt time.Time
}
