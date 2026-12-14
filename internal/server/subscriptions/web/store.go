package web

import (
	"laz/internal/common/digest"

	"laz/internal/server/common/model"
	"laz/internal/server/subscriptions"
)

// Store declares the persistence operations required by this consumer.
type Store interface {
	subscriptions.AccessStore
	subscriptions.ExportStore

	GroupByTokenHash(digest.SHA256) (model.ConnectionGroup, error)
}
