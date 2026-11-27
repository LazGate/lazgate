package admin

import (
	"laz/internal/server/common/model"
)

// AuditStore declares the persistence operations required by this consumer.
type AuditStore interface {
	QueryAuditLogs(model.AuditQuery) ([]model.AuditLog, error)
}
