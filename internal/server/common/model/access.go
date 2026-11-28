package model

import (
	"time"

	"laz/internal/common/util"
)

const (
	ConnectionLimitUnlimited = -1
)

type PolicyTag struct {
	AllNodes        bool
	ID              util.UUID
	Slug            string
	Name            string
	AllowedNodeIDs  []util.UUID
	ConnectionLimit int
	Status          Status
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type UserPolicyTag struct {
	ID        util.UUID
	UserID    util.UUID
	TagID     util.UUID
	CreatedAt time.Time
}

type EffectiveConnectionPolicy struct {
	AllowedNodeIDs  []util.UUID
	ConnectionLimit int
}
