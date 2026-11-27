package subscriptions

import (
	"crypto/subtle"
	"errors"
	"time"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/apperrors"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

type AccessStore interface {
	GetConnectionSubscriptionToken(util.UUID) (model.ConnectionSubscriptionToken, error)
	GetConnectionSubscriptionTokenByHash(digest.SHA256) (model.ConnectionSubscriptionToken, error)
	GetConnection(util.UUID) (model.Connection, error)
	GetUser(util.UUID) (model.User, error)
	TouchConnectionSubscriptionToken(util.UUID) error
}
type Access struct{ store AccessStore }

func NewAccess(st AccessStore) *Access { return &Access{store: st} }
func (a *Access) TokenByID(id util.UUID) (model.ConnectionSubscriptionToken, bool, error) {
	token, err := a.store.GetConnectionSubscriptionToken(id)
	if errors.Is(err, storageerrors.ErrNotFound) {
		return model.ConnectionSubscriptionToken{}, false, nil
	}
	if err != nil {
		return model.ConnectionSubscriptionToken{}, false, err
	}
	if token.Status != model.StatusActive {
		return model.ConnectionSubscriptionToken{}, false, nil
	}
	if !token.ExpiresAt.IsZero() && time.Now().UTC().After(token.ExpiresAt) {
		return model.ConnectionSubscriptionToken{}, false, nil
	}
	connection, err := a.store.GetConnection(token.ConnectionID)
	if err != nil || connection.DesiredStatus == model.ConnectionStatusDeleted {
		return model.ConnectionSubscriptionToken{}, false, nil
	}
	user, err := a.store.GetUser(connection.UserID)
	if err != nil || user.Status != model.UserStatusActive {
		return model.ConnectionSubscriptionToken{}, false, nil
	}
	_ = a.store.TouchConnectionSubscriptionToken(token.ID)
	return token, true, nil
}

func (a *Access) Authenticate(raw string) (model.ConnectionSubscriptionToken, error) {
	if raw == "" {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "token is required"}
	}
	parsedToken, err := accesstoken.Parse(raw)
	if err != nil || parsedToken.IsZero() {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invalid token"}
	}
	hash := parsedToken.Hash()
	token, err := a.store.GetConnectionSubscriptionTokenByHash(hash)
	if err != nil || subtle.ConstantTimeCompare(token.TokenHash[:], hash[:]) != 1 {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invalid token"}
	}
	if token.Status != model.StatusActive || (!token.ExpiresAt.IsZero() && time.Now().UTC().After(token.ExpiresAt)) {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Forbidden, Message: "token is not active"}
	}
	connection, err := a.store.GetConnection(token.ConnectionID)
	if err != nil || connection.DesiredStatus == model.ConnectionStatusDeleted {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Forbidden, Message: "connection is unavailable"}
	}
	user, err := a.store.GetUser(connection.UserID)
	if err != nil || user.Status != model.UserStatusActive {
		return model.ConnectionSubscriptionToken{}, apperrors.Failure{Kind: apperrors.Forbidden, Message: "user is not active"}
	}
	_ = a.store.TouchConnectionSubscriptionToken(token.ID)
	return token, nil
}
