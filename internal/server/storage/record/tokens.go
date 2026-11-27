package record

import (
	"time"

	digest "laz/internal/common/digest"
	"laz/internal/common/util"
)

type UserPortalToken struct {
	ID             util.UUID
	UserID         util.UUID
	TokenEncrypted string
	TokenHash      digest.SHA256
	Status         string
	ExpiresAt      time.Time
	LastUsedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

type ConnectionSubscriptionToken struct {
	ID             util.UUID
	ConnectionID   util.UUID
	TokenEncrypted string
	TokenHash      digest.SHA256
	Status         string
	ExpiresAt      time.Time
	LastUsedAt     time.Time
	CreatedAt      time.Time
	UpdatedAt      time.Time
}
