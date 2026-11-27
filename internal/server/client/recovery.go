package client

import (
	"laz/internal/common/util"
	"laz/internal/server/common/apperrors"
	"laz/internal/server/common/model"
)

// ConsumeRecoveryCode preserves single-use recovery and revokes existing sessions
// before a replacement password/session is created.
func (a *Auth) ConsumeRecoveryCode(userID util.UUID, value string) error {
	identity, err := a.store.FindActiveUserIdentityByUserID(userID)
	if err != nil {
		return err
	}
	matched := false
	for _, code := range a.store.ListAuthRecoveryCodes(identity.ID) {
		if code.Status == model.StatusActive && code.CodeHash == RecoveryCodeHash(value) {
			matched = true
			_, _ = a.store.MarkAuthRecoveryCodeUsed(code.ID)
			break
		}
	}
	if !matched {
		return apperrors.Failure{Kind: apperrors.Unauthenticated, Message: "invalid credentials"}
	}
	_ = a.store.RevokeAuthSessionsByIdentityID(identity.ID)
	return nil
}
