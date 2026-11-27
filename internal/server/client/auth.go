package client

import (
	"crypto/rand"
	"encoding/base32"
	"errors"
	"fmt"
	"laz/internal/server/common/storageerrors"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/bcrypt"

	digest "laz/internal/common/digest"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
)

type Auth struct{ store AuthStore }

func NewAuth(st AuthStore) *Auth { return &Auth{store: st} }

const (
	StrongSessionTTL = 10 * time.Minute

	StrongRefreshTTL = 40 * time.Minute

	StrongRefreshAbsoluteTTL = 6 * time.Hour

	UserPasswordMinLen = 6

	StrongLockAttempts = 10

	StrongLockDuration = 15 * time.Minute
)

var weakUserPasswords = map[string]bool{
	"admin":    true,
	"password": true,
	"123456":   true,
	"12345678": true,
	"qwerty":   true,
	"letmein":  true,
}

type StrongAuthContext struct {
	StreamInfo *sessionstreams.SessionInfo `json:"-"`
	Identity   model.AuthIdentity
	Session    model.AuthSession
	User       model.User
}

type StrongTokens struct {
	Access  accesstoken.Token
	Refresh accesstoken.Token
}

type ClientAuthErrInvalid struct{}

func (ClientAuthErrInvalid) Error() string { return "invalid credentials" }

type ClientAuthErrLocked struct{}

func (ClientAuthErrLocked) Error() string { return "temporarily locked" }

func (a *Auth) ValidateUserPassword(login, password string) error {
	password = strings.TrimSpace(password)
	if len(password) < UserPasswordMinLen {
		return fmt.Errorf("password must be at least %d characters", UserPasswordMinLen)
	}
	if strings.EqualFold(strings.TrimSpace(login), password) || weakUserPasswords[strings.ToLower(password)] {
		return errors.New("password is too weak")
	}
	if !HasRequiredUserPasswordComposition(password) {
		return errors.New("password must include at least one letter, one digit, and one symbol")
	}
	return nil
}

func HasRequiredUserPasswordComposition(password string) bool {
	var hasLetter, hasDigit, hasSymbol bool
	for _, r := range password {
		switch {
		case unicode.IsLetter(r):
			hasLetter = true
		case unicode.IsDigit(r):
			hasDigit = true
		default:
			hasSymbol = true
		}
	}
	return hasLetter && hasDigit && hasSymbol
}

func (a *Auth) SetupStrongUser(user model.User, password string) (StrongTokens, model.AuthIdentity, model.AuthSession, error) {
	if err := a.ValidateUserPassword(user.Username, password); err != nil {
		return StrongTokens{}, model.AuthIdentity{}, model.AuthSession{}, err
	}
	identity, err := a.store.FindActiveUserIdentityByUserID(user.ID)
	if errors.Is(err, storageerrors.ErrNotFound) {
		identity, err = a.store.CreateAuthIdentity(model.AuthIdentity{
			Kind:   model.AuthIdentityKindUser,
			Login:  user.Username,
			UserID: user.ID,
			Status: model.StatusActive,
		})
	}
	if err != nil {
		return StrongTokens{}, model.AuthIdentity{}, model.AuthSession{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return StrongTokens{}, model.AuthIdentity{}, model.AuthSession{}, err
	}
	credential, err := a.store.GetAuthCredential(identity.ID, model.AuthCredentialTypePassword)
	if errors.Is(err, storageerrors.ErrNotFound) {
		_, err = a.store.CreateAuthCredential(model.AuthCredential{IdentityID: identity.ID, Type: model.AuthCredentialTypePassword, SecretHash: string(hash), Status: model.StatusActive})
	} else if err == nil {
		credential.SecretHash = string(hash)
		credential.FailedAttempts = 0
		credential.LockedUntil = time.Time{}
		credential.Status = model.StatusActive
		_, err = a.store.UpdateAuthCredential(credential)
	}
	if err != nil {
		return StrongTokens{}, model.AuthIdentity{}, model.AuthSession{}, err
	}
	return a.CreateStrongSession(identity, user.ID)
}

func (a *Auth) LoginStrongUser(user model.User, password string) (StrongTokens, model.AuthIdentity, model.AuthSession, error) {
	identity, err := a.store.FindActiveUserIdentityByUserID(user.ID)
	if err != nil {
		return StrongTokens{}, model.AuthIdentity{}, model.AuthSession{}, err
	}
	credential, err := a.store.GetAuthCredential(identity.ID, model.AuthCredentialTypePassword)
	if err != nil || credential.Status != model.StatusActive {
		return StrongTokens{}, model.AuthIdentity{}, model.AuthSession{}, err
	}
	if !credential.LockedUntil.IsZero() && time.Now().UTC().Before(credential.LockedUntil) {
		return StrongTokens{}, model.AuthIdentity{}, model.AuthSession{}, ClientAuthErrLocked{}
	}
	if bcrypt.CompareHashAndPassword([]byte(credential.SecretHash), []byte(password)) != nil {
		credential.FailedAttempts++
		if credential.FailedAttempts >= StrongLockAttempts {
			credential.LockedUntil = time.Now().UTC().Add(StrongLockDuration)
		}
		_, _ = a.store.UpdateAuthCredential(credential)
		return StrongTokens{}, model.AuthIdentity{}, model.AuthSession{}, ClientAuthErrInvalid{}
	}
	credential.FailedAttempts = 0
	credential.LockedUntil = time.Time{}
	_, _ = a.store.UpdateAuthCredential(credential)
	return a.CreateStrongSession(identity, user.ID)
}

func (a *Auth) CreateStrongSession(identity model.AuthIdentity, userID util.UUID) (StrongTokens, model.AuthIdentity, model.AuthSession, error) {
	raw, err := accesstoken.New()
	if err != nil {
		return StrongTokens{}, model.AuthIdentity{}, model.AuthSession{}, err
	}
	refresh, err := accesstoken.New()
	if err != nil {
		return StrongTokens{}, model.AuthIdentity{}, model.AuthSession{}, err
	}
	now := time.Now().UTC()
	session, err := a.store.CreateAuthSession(model.AuthSession{IdentityID: identity.ID, UserID: userID, TokenHash: raw.Hash(), RefreshTokenHash: refresh.Hash(), RefreshExpiresAt: now.Add(StrongRefreshTTL), RefreshAbsoluteUntil: now.Add(StrongRefreshAbsoluteTTL), Status: model.StatusActive, ExpiresAt: now.Add(StrongSessionTTL)})
	return StrongTokens{Access: raw, Refresh: refresh}, identity, session, err
}

func (a *Auth) StrongContextFromSession(session model.AuthSession) (StrongAuthContext, bool) {
	if session.Status != model.StatusActive || (!session.ExpiresAt.IsZero() && time.Now().UTC().After(session.ExpiresAt)) {
		return StrongAuthContext{}, false
	}
	return a.StrongContextFromSessionIgnoringAccessExpiry(session)
}

func (a *Auth) StrongContextFromSessionIgnoringAccessExpiry(session model.AuthSession) (StrongAuthContext, bool) {
	streamInfo := a.store.SessionStreams().Lookup(session.ID, session.TokenHash)
	if session.Status != model.StatusActive || (!session.SessionExpiresAt().IsZero() && !time.Now().Before(session.SessionExpiresAt())) {
		return StrongAuthContext{}, false
	}
	identity, err := a.store.GetAuthIdentity(session.IdentityID)
	if err != nil || identity.Kind != model.AuthIdentityKindUser || identity.Status != model.StatusActive {
		return StrongAuthContext{}, false
	}
	user, err := a.store.GetUser(identity.UserID)
	if err != nil || user.System || user.Status != model.UserStatusActive {
		return StrongAuthContext{}, false
	}
	return StrongAuthContext{Identity: identity, Session: session, User: user, StreamInfo: streamInfo}, true
}

func NewStrongRecoveryCode() (string, digest.SHA256, error) {
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", digest.SHA256{}, err
	}
	encoded := strings.TrimRight(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(raw), "=")
	code := encoded[:4] + "-" + encoded[4:8] + "-" + encoded[8:12]
	return code, RecoveryCodeHash(code), nil
}

func RecoveryCodeHash(code string) digest.SHA256 {
	return digest.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
}
