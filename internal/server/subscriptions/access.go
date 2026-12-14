package subscriptions

import (
	"crypto/subtle"
	"time"

	digest "laz/internal/common/digest"

	"laz/internal/common/util"
	"laz/internal/server/common/apperrors"
	"laz/internal/server/common/model"
	"laz/internal/server/common/subcode"
)

type AccessStore interface {
	SubscriptionTokenHashByCode(digest.SHA256) (digest.SHA256, error)
	GetConnectionSubscriptionTokenByHash(digest.SHA256) (model.ConnectionSubscriptionToken, error)
	GetConnection(util.UUID) (model.Connection, error)
	GetUser(util.UUID) (model.User, error)
	TouchConnectionSubscriptionToken(util.UUID) error
}
type Access struct{ store AccessStore }

func NewAccess(st AccessStore) *Access { return &Access{store: st} }
func (a *Access) TokenHash(raw string) (digest.SHA256, error) {
	if !subcode.Valid(raw) {
		return digest.SHA256{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invalid token"}
	}
	return a.store.SubscriptionTokenHashByCode(digest.Sum256([]byte(raw)))
}
func (a *Access) Authenticate(raw string) (model.ConnectionSubscriptionToken, error) {
	if raw == "" {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "token is required"}
	}
	hash, err := a.TokenHash(raw)
	if err != nil {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invalid token"}
	}

	token, err := a.store.GetConnectionSubscriptionTokenByHash(hash)
	if err != nil || subtle.ConstantTimeCompare(token.TokenHash[:], hash[:]) != 1 {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invalid token"}
	}
	if token.Status != model.StatusActive || (!token.ExpiresAt.IsZero() && time.Now().UTC().After(token.ExpiresAt)) {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Forbidden, Message: "token is not active"}
	}
	connection, err := a.store.GetConnection(token.ConnectionID)
	if err != nil || connection.DesiredStatus != model.ConnectionStatusActive {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Forbidden, Message: "connection is unavailable"}
	}
	user, err := a.store.GetUser(connection.UserID)
	if err != nil || user.Status != model.UserStatusActive {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Forbidden, Message: "user is not active"}
	}
	_ = a.store.TouchConnectionSubscriptionToken(token.ID)
	return token, nil
}
