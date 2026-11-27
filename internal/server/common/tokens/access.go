package tokens

import (
	"crypto/subtle"
	"time"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/apperrors"
	"laz/internal/server/common/model"
)

type PortalStore interface {
	GetUserPortalTokenByHash(digest.SHA256) (model.UserPortalToken, error)
	GetUser(util.UUID) (model.User, error)
	TouchUserPortalToken(util.UUID) error
}

func AuthenticatePortal(st PortalStore, raw string) (model.UserPortalToken, error) {
	if raw == "" {
		return model.UserPortalToken{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "token is required"}
	}
	parsedToken, err := accesstoken.Parse(raw)
	if err != nil || parsedToken.IsZero() {
		return model.UserPortalToken{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invalid token"}
	}
	hash := parsedToken.Hash()
	return AuthenticatePortalHash(st, hash)
}

// AuthenticatePortalHash is used only after validating a signed portal cookie.
func AuthenticatePortalHash(st PortalStore, hash digest.SHA256) (model.UserPortalToken, error) {
	if hash.IsZero() {
		return model.UserPortalToken{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invalid token"}
	}
	token, err := st.GetUserPortalTokenByHash(hash)
	if err != nil || subtle.ConstantTimeCompare(token.TokenHash[:], hash[:]) != 1 {
		return model.UserPortalToken{}, apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invalid token"}
	}
	if token.Status != model.StatusActive {
		return model.UserPortalToken{}, apperrors.Failure{Kind: apperrors.Forbidden, Message: "token is not active"}
	}
	if !token.ExpiresAt.IsZero() && time.Now().UTC().After(token.ExpiresAt) {
		return model.UserPortalToken{}, apperrors.Failure{Kind: apperrors.Forbidden, Message: "token is expired"}
	}
	user, err := st.GetUser(token.UserID)
	if err != nil {
		return model.UserPortalToken{}, err
	}
	if user.System || user.Status != model.UserStatusActive {
		return model.UserPortalToken{}, apperrors.Failure{Kind: apperrors.Forbidden, Message: "user is not active"}
	}
	_ = st.TouchUserPortalToken(token.ID)
	return token, nil
}
