package web

import (
	"laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/subscriptions"
)

// Store declares the persistence operations required by this consumer.
type Store interface {
	subscriptions.AccessStore
	GetShortLink(id token.Token) (model.ShortLink, error)
	Summary(userID util.UUID) (model.UserSummary, error)
}
