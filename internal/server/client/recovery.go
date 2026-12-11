package client

import (
	"errors"
	"laz/internal/server/common/apperrors"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"

	"golang.org/x/crypto/bcrypt"
)

func (a *Auth) RecoverStrongUser(user model.User, code, password string) (StrongTokens, string, error) {
	defer a.lockPassword(user.ID)()
	if err := a.ValidateUserPassword(user.Username, password); err != nil {
		return StrongTokens{}, "", apperrors.Failure{Kind: apperrors.Invalid, Message: err.Error()}
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return StrongTokens{}, "", err
	}
	identity, err := a.store.FindActiveUserIdentityByUserID(user.ID)
	if err != nil {
		return StrongTokens{}, "", err
	}
	next, nextHash, err := NewStrongRecoveryCode()
	if err != nil {
		return StrongTokens{}, "", err
	}
	tokens, session, err := newStrongSession(identity.ID, user.ID)
	if err != nil {
		return StrongTokens{}, "", err
	}
	_, err = a.store.RecoverUserPassword(session, RecoveryCodeHash(code), nextHash, string(hash))
	if errors.Is(err, storageerrors.ErrNotFound) {
		return StrongTokens{}, "", apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invalid credentials"}
	}
	if err != nil {
		return StrongTokens{}, "", err
	}
	return tokens, next, nil
}

// Serialize rotation with password recovery and login. A request authenticated
// before another rotation must not replace the code that rotation just issued.
func (a *Auth) RotateRecoveryCode(ctx StrongAuthContext) (string, error) {
	defer a.lockPassword(ctx.User.ID)()
	if a.store.SessionStreams().Lookup(ctx.Session.ID, ctx.Session.TokenHash) == nil {
		return "", apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "strong session required"}
	}
	code, hash, err := NewStrongRecoveryCode()
	if err != nil {
		return "", err
	}
	if err = a.store.IssueRecoveryCode(ctx.Identity.ID, hash); err != nil {
		return "", err
	}
	return code, nil
}
