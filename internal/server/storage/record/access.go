package record

import (
	"time"

	"laz/internal/common/util"
)

type PolicyTag struct {
	AllNodes        bool
	ID              util.UUID
	Slug            string
	Name            string
	AllowedNodeIDs  []util.UUID
	ConnectionLimit int
	Status          string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

type UserPolicyTag struct {
	ID        util.UUID
	UserID    util.UUID
	TagID     util.UUID
	CreatedAt time.Time
}
