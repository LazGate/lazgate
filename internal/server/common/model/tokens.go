package model

import (
	"time"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
)

type UserPortalToken struct {
	ID         util.UUID
	UserID     util.UUID
	Token      accesstoken.Token
	TokenHash  digest.SHA256
	Status     Status
	ExpiresAt  time.Time
	LastUsedAt time.Time
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

type ConnectionSubscriptionToken struct {
	ID           util.UUID
	ConnectionID util.UUID
	Token        accesstoken.Token
	TokenHash    digest.SHA256
	Status       Status
	ExpiresAt    time.Time
	LastUsedAt   time.Time
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

type ShortLink struct {
	ID                  accesstoken.Token
	SubscriptionTokenID util.UUID
	Profile             string
	EncryptedURL        string
	Status              Status
	CreatedAt           time.Time
}
