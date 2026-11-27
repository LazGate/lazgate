package model

import (
	"time"

	"laz/internal/common/util"
)

type AuditLog struct {
	ID         util.UUID
	Actor      string
	Action     string
	EntityType string
	EntityID   util.UUID
	Details    string
	CreatedAt  time.Time
}

type AuditQuery struct {
	Actor      string
	Action     string
	EntityType string
	EntityID   util.UUID
	From       time.Time
	To         time.Time
	BeforeTime time.Time
	BeforeID   util.UUID
	Limit      int
}
