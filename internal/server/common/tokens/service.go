package tokens

import (
	"errors"
	"time"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

type Store interface {
	CreateUserPortalToken(model.UserPortalToken) (model.UserPortalToken, error)
	ReusableUserPortalToken(util.UUID, time.Time) (model.UserPortalToken, error)
}

type Service struct{ store Store }

func New(st Store) *Service { return &Service{store: st} }

func (s *Service) GetOrCreatePortal(userID util.UUID, expiresAt time.Time) (accesstoken.Token, model.UserPortalToken, error) {
	if expiresAt.IsZero() {
		now := time.Now().UTC()
		item, err := s.store.ReusableUserPortalToken(userID, now)
		if err != nil && !errors.Is(err, storageerrors.ErrNotFound) {
			return accesstoken.Token{}, model.UserPortalToken{}, err
		}
		if err == nil && reusable(item.Status, item.Token, item.ExpiresAt, now) {
			return item.Token, item, nil
		}
	}
	raw, err := accesstoken.New()
	if err != nil {
		return accesstoken.Token{}, model.UserPortalToken{}, err
	}
	record, err := s.store.CreateUserPortalToken(model.UserPortalToken{UserID: userID, Token: raw, TokenHash: raw.Hash(), ExpiresAt: expiresAt})
	return raw, record, err
}

func reusable(status model.Status, token accesstoken.Token, expiresAt, now time.Time) bool {
	return status == model.StatusActive && !token.IsZero() && (expiresAt.IsZero() || !now.After(expiresAt))
}
