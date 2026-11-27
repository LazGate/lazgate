package record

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
