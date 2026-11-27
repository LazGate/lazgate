package admin

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"golang.org/x/crypto/bcrypt"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/actor"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
)

type Role string
type Permission string

const (
	RoleOwner  Role = "owner"
	RoleAdmin  Role = "admin"
	RoleViewer Role = "viewer"

	PermissionAdminRead      Permission = "admin:read"
	PermissionUsersWrite     Permission = "users:write"
	PermissionNodesWrite     Permission = "nodes:write"
	PermissionAccessWrite    Permission = "connection:write"
	PermissionTokensWrite    Permission = "tokens:write"
	PermissionProvisionWrite Permission = "provision:write"
	PermissionAuditRead      Permission = "audit:read"
	PermissionSettingsWrite  Permission = "settings:write"
)

const (
	passwordCredentialType = model.AuthCredentialTypePassword
	passwordMinLength      = 6
	lockoutAttempts        = 10
	lockoutDuration        = 15 * time.Minute
	accessTTL              = 10 * time.Minute
	refreshTTL             = 40 * time.Minute
	refreshAbsoluteTTL     = 6 * time.Hour
	csrfTTL                = accessTTL
	refreshReuseGrace      = 10 * time.Second
)

var weakPasswords = map[string]bool{
	"admin":    true,
	"password": true,
	"123456":   true,
	"12345678": true,
	"qwerty":   true,
	"letmein":  true,
}

var ErrPasswordChangeRequired = errors.New("password change required")

type Principal struct {
	StreamTokenHash digest.SHA256               `json:"-"`
	StreamInfo      *sessionstreams.SessionInfo `json:"-"`
	Name            string                      `json:"name"`
	Role            Role                        `json:"role"`
	Permissions     []Permission                `json:"permissions"`
	IdentityID      util.UUID                   `json:"identity_id,omitempty"`
	SessionID       util.UUID                   `json:"session_id,omitempty"`
}

type AuthStore interface {
	LockAdminAuth() func()
	SetAdminPassword(util.UUID, string, bool, util.UUID) error
	SessionStreams() *sessionstreams.Registry
	CreateAuthIdentity(model.AuthIdentity) (model.AuthIdentity, error)
	GetAuthIdentity(id util.UUID) (model.AuthIdentity, error)
	UpdateAuthIdentity(model.AuthIdentity) (model.AuthIdentity, error)
	ListAdminIdentityProfiles() []model.AdminIdentityProfile
	FindActiveAdminIdentityByLogin(login string) (model.AuthIdentity, error)
	CreateAuthCredential(model.AuthCredential) (model.AuthCredential, error)
	UpdateAuthCredential(model.AuthCredential) (model.AuthCredential, error)
	GetAuthCredential(identityID util.UUID, credentialType model.AuthCredentialType) (model.AuthCredential, error)
	CreateAuthSession(model.AuthSession) (model.AuthSession, error)
	GetAuthSessionByTokenHash(tokenHash digest.SHA256) (model.AuthSession, error)
	GetActiveAuthSessionByTokenHash(tokenHash digest.SHA256) (model.AuthSession, error)
	GetActiveAuthSessionByRefreshHash(refreshHash digest.SHA256) (model.AuthSession, error)
	GetAuthSessionByRefreshHashForRotation(refreshHash digest.SHA256, graceWindow time.Duration) (model.AuthSession, error)
	RotateAuthRefreshToken(oldRefreshHash digest.SHA256, tokenHash digest.SHA256, expiresAt time.Time, refreshHash digest.SHA256, refreshExpiresAt time.Time, graceWindow time.Duration) (model.RefreshTokenRotation, error)
	UpdateAuthSessionTokens(sessionID util.UUID, tokenHash digest.SHA256, expiresAt time.Time, refreshHash digest.SHA256, refreshExpiresAt time.Time) (model.AuthSession, error)
	UpdateAuthSessionPresence(sessionID util.UUID, lastSeenAt time.Time, onlineUntil time.Time) (model.AuthSession, error)
	RevokeAuthSessionsByIdentityID(identityID util.UUID) error
	CreateAdminProfile(model.AdminProfile) (model.AdminProfile, error)
	GetAdminProfile(identityID util.UUID) (model.AdminProfile, error)
	UpdateAdminProfile(model.AdminProfile) (model.AdminProfile, error)
}

type AuthConfig struct {
	Store      AuthStore
	CookieName string
	CookiePath string
	SessionTTL time.Duration
	CSRFSecret string
}

type Authenticator struct {
	store      AuthStore
	cookieName string
	cookiePath string
	sessionTTL time.Duration
	csrfSecret []byte
}

func NewAuthenticator(config AuthConfig) *Authenticator {
	cookieName := strings.TrimSpace(config.CookieName)
	if cookieName == "" {
		cookieName = "laz_admin_session"
	}
	cookiePath := normalizeCookiePath(config.CookiePath)
	sessionTTL := config.SessionTTL
	if sessionTTL <= 0 {
		sessionTTL = accessTTL
	}
	csrfSecret := []byte(strings.TrimSpace(config.CSRFSecret))
	if len(csrfSecret) == 0 {
		csrfSecret = []byte("laz-admin-csrf-development-secret")
	}
	a := &Authenticator{
		store:      config.Store,
		cookieName: cookieName,
		cookiePath: cookiePath,
		sessionTTL: sessionTTL,
		csrfSecret: csrfSecret,
	}
	return a
}

func (a *Authenticator) AuthenticateSessionToken(raw string) (Principal, model.AuthSession, bool) {
	if a == nil || a.store == nil {
		return Principal{}, model.AuthSession{}, false
	}
	if strings.TrimSpace(raw) == "" {
		return Principal{}, model.AuthSession{}, false
	}
	token, err := accesstoken.Parse(raw)
	if err != nil || token.IsZero() {
		return Principal{}, model.AuthSession{}, false
	}
	session, err := a.store.GetActiveAuthSessionByTokenHash(token.Hash())
	if err != nil || session.Status != model.StatusActive {
		return Principal{}, model.AuthSession{}, false
	}
	if (!session.ExpiresAt.IsZero() && !time.Now().Before(session.ExpiresAt)) || (!session.SessionExpiresAt().IsZero() && !time.Now().Before(session.SessionExpiresAt())) {
		return Principal{}, model.AuthSession{}, false
	}
	streamInfo := a.store.SessionStreams().Lookup(session.ID, session.TokenHash)
	identity, err := a.store.GetAuthIdentity(session.IdentityID)
	if err != nil || identity.Status != model.StatusActive || identity.MustChangePassword {
		return Principal{}, model.AuthSession{}, false
	}
	profile, err := a.store.GetAdminProfile(identity.ID)
	if err != nil || profile.Status != model.StatusActive {
		return Principal{}, model.AuthSession{}, false
	}
	role := Role(profile.Role)
	return Principal{Name: identity.Login, Role: role, Permissions: PermissionsForRole(role), IdentityID: identity.ID, SessionID: session.ID, StreamInfo: streamInfo, StreamTokenHash: session.TokenHash}, session, true
}

type LoginResult struct {
	Principal               Principal
	Session                 model.AuthSession
	SessionToken            accesstoken.Token
	RefreshToken            accesstoken.Token
	CSRFToken               string
	MustChangePassword      bool
	PasswordChangeToken     accesstoken.Token
	PasswordChangeSessionID util.UUID
}

func (a *Authenticator) LoginWithPassword(login, password string) (LoginResult, error) {
	if a == nil || a.store == nil {
		return LoginResult{}, ErrInvalidCredentials
	}
	unlock := a.store.LockAdminAuth()
	defer unlock()
	identity, err := a.store.FindActiveAdminIdentityByLogin(strings.TrimSpace(login))
	if err != nil || identity.Status != model.StatusActive {
		return LoginResult{}, ErrInvalidCredentials
	}
	credential, err := a.store.GetAuthCredential(identity.ID, passwordCredentialType)
	if err != nil || credential.Status != model.StatusActive {
		return LoginResult{}, ErrInvalidCredentials
	}
	if !credential.LockedUntil.IsZero() && time.Now().UTC().Before(credential.LockedUntil) {
		return LoginResult{}, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(credential.SecretHash), []byte(password)) != nil {
		_ = a.recordFailedLogin(credential)
		return LoginResult{}, ErrInvalidCredentials
	}
	if credential.FailedAttempts != 0 || !credential.LockedUntil.IsZero() {
		credential.FailedAttempts = 0
		credential.LockedUntil = time.Time{}
		_, _ = a.store.UpdateAuthCredential(credential)
	}
	if identity.MustChangePassword {
		changeToken, err := accesstoken.New()
		if err != nil {
			return LoginResult{}, err
		}
		limited, err := a.store.CreateAuthSession(model.AuthSession{
			IdentityID: identity.ID,
			TokenHash:  changeToken.Hash(),
			Status:     model.StatusHeld,
			ExpiresAt:  time.Now().UTC().Add(15 * time.Minute),
		})
		if err != nil {
			return LoginResult{}, err
		}
		return LoginResult{MustChangePassword: true, PasswordChangeToken: changeToken, PasswordChangeSessionID: limited.ID}, ErrPasswordChangeRequired
	}
	return a.issueNormalSession(identity)
}

func (a *Authenticator) ChangePassword(rawChangeToken, newPassword string) (LoginResult, error) {
	if a == nil || a.store == nil {
		return LoginResult{}, ErrInvalidCredentials
	}
	changeToken, err := accesstoken.Parse(rawChangeToken)
	if err != nil || changeToken.IsZero() {
		return LoginResult{}, ErrInvalidCredentials
	}
	unlock := a.store.LockAdminAuth()
	defer unlock()
	session, err := a.store.GetAuthSessionByTokenHash(changeToken.Hash())
	if err != nil || session.Status != model.StatusHeld || (!session.ExpiresAt.IsZero() && time.Now().UTC().After(session.ExpiresAt)) {
		return LoginResult{}, ErrInvalidCredentials
	}
	identity, err := a.store.GetAuthIdentity(session.IdentityID)
	if err != nil || identity.Status != model.StatusActive || !identity.MustChangePassword {
		return LoginResult{}, ErrInvalidCredentials
	}
	if err := ValidateAdminPassword(identity.Login, newPassword); err != nil {
		return LoginResult{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return LoginResult{}, err
	}
	if err := a.store.SetAdminPassword(identity.ID, string(hash), false, util.UUID{}); err != nil {
		return LoginResult{}, err
	}
	identity.MustChangePassword = false
	return a.issueNormalSession(identity)
}

func (a *Authenticator) Logout(raw string) error {
	_, session, ok := a.AuthenticateSessionToken(raw)
	if !ok {
		return ErrInvalidCredentials
	}
	return a.store.RevokeAuthSessionsByIdentityID(session.IdentityID)
}

func (a *Authenticator) IssueSession(identity model.AuthIdentity) (LoginResult, error) {
	unlock := a.store.LockAdminAuth()
	defer unlock()
	current, err := a.store.GetAuthIdentity(identity.ID)
	if err != nil || current.Status != model.StatusActive || current.MustChangePassword {
		return LoginResult{}, ErrInvalidCredentials
	}
	return a.issueNormalSession(current)
}

func (a *Authenticator) issueNormalSession(identity model.AuthIdentity) (LoginResult, error) {
	profile, err := a.store.GetAdminProfile(identity.ID)
	if err != nil || profile.Status != model.StatusActive {
		return LoginResult{}, ErrInvalidCredentials
	}
	now := time.Now().UTC()
	sessionToken, err := accesstoken.New()
	if err != nil {
		return LoginResult{}, err
	}
	refreshToken, err := accesstoken.New()
	if err != nil {
		return LoginResult{}, err
	}
	session, err := a.store.CreateAuthSession(model.AuthSession{
		IdentityID:           identity.ID,
		UserID:               identity.UserID,
		TokenHash:            sessionToken.Hash(),
		RefreshTokenHash:     refreshToken.Hash(),
		RefreshExpiresAt:     now.Add(refreshTTL),
		RefreshAbsoluteUntil: now.Add(refreshAbsoluteTTL),
		Status:               model.StatusActive,
		ExpiresAt:            now.Add(a.sessionTTL),
	})
	if err != nil {
		return LoginResult{}, err
	}
	principal := Principal{Name: identity.Login, Role: Role(profile.Role), Permissions: PermissionsForRole(Role(profile.Role)), IdentityID: identity.ID, SessionID: session.ID}
	csrfToken := a.NewCSRFToken(session.ID)
	return LoginResult{Principal: principal, Session: session, SessionToken: sessionToken, RefreshToken: refreshToken, CSRFToken: csrfToken}, nil
}

func (a *Authenticator) Refresh(rawRefreshToken, csrfToken string) (LoginResult, error) {
	if a == nil || a.store == nil {
		return LoginResult{}, ErrInvalidCredentials
	}
	now := time.Now().UTC()
	parsedRefresh, err := accesstoken.Parse(rawRefreshToken)
	if err != nil || parsedRefresh.IsZero() {
		return LoginResult{}, ErrInvalidCredentials
	}
	refreshHash := parsedRefresh.Hash()
	sessionToken, err := accesstoken.New()
	if err != nil {
		return LoginResult{}, err
	}
	refreshToken, err := accesstoken.New()
	if err != nil {
		return LoginResult{}, err
	}
	session, err := a.store.GetAuthSessionByRefreshHashForRotation(refreshHash, refreshReuseGrace)
	if err != nil || session.RefreshTokenHash.IsZero() || now.After(session.RefreshExpiresAt) || now.After(session.RefreshAbsoluteUntil) {
		return LoginResult{}, ErrInvalidCredentials
	}
	if !a.ValidateCSRF(session, csrfToken) {
		return LoginResult{}, ErrInvalidCredentials
	}
	identity, err := a.store.GetAuthIdentity(session.IdentityID)
	if err != nil || identity.Status != model.StatusActive || identity.MustChangePassword {
		return LoginResult{}, ErrInvalidCredentials
	}
	profile, err := a.store.GetAdminProfile(identity.ID)
	if err != nil || profile.Status != model.StatusActive {
		return LoginResult{}, ErrInvalidCredentials
	}
	rotation, err := a.store.RotateAuthRefreshToken(refreshHash, sessionToken.Hash(), now.Add(a.sessionTTL), refreshToken.Hash(), now.Add(refreshTTL), refreshReuseGrace)
	if err != nil {
		return LoginResult{}, err
	}
	session = rotation.Session
	if rotation.Grace && !rotation.GraceRefreshToken.TokenHash.IsZero() {
		session.RefreshTokenHash = rotation.GraceRefreshToken.TokenHash
	}
	role := Role(profile.Role)
	principal := Principal{Name: identity.Login, Role: role, Permissions: PermissionsForRole(role), IdentityID: identity.ID, SessionID: session.ID}
	return LoginResult{Principal: principal, Session: session, SessionToken: sessionToken, RefreshToken: refreshToken, CSRFToken: a.NewCSRFToken(session.ID)}, nil
}

func (a *Authenticator) recordFailedLogin(credential model.AuthCredential) error {
	credential.FailedAttempts++
	if credential.FailedAttempts >= lockoutAttempts {
		credential.LockedUntil = time.Now().UTC().Add(lockoutDuration)
	}
	_, err := a.store.UpdateAuthCredential(credential)
	return err
}

func (a *Authenticator) CookieName() string {
	if a == nil || a.cookieName == "" {
		return "laz_admin_session"
	}
	return a.cookieName
}

func (a *Authenticator) CookiePath() string {
	if a == nil || a.cookiePath == "" {
		return "/"
	}
	return a.cookiePath
}

func (a *Authenticator) RefreshCookieName() string {
	return a.CookieName() + "_refresh"
}

func (a *Authenticator) Timings(session model.AuthSession) map[string]any {
	now := time.Now().UTC()
	refreshAfter := session.ExpiresAt.Add(-2 * time.Minute)
	if refreshAfter.Before(now) {
		refreshAfter = now
	}
	return map[string]any{
		"access_expires_at":  session.ExpiresAt,
		"refresh_expires_at": session.RefreshExpiresAt,
		"refresh_after":      refreshAfter,
		"server_time":        now,
	}
}

func normalizeCookiePath(value string) string {
	value = strings.TrimSpace(value)
	if value == "" || value == "/" {
		return "/"
	}
	return "/" + strings.Trim(value, "/")
}

func (a *Authenticator) ValidateCSRF(session model.AuthSession, token string) bool {
	token = strings.TrimSpace(token)
	if token == "" || a == nil {
		return false
	}
	parts := strings.Split(token, ":")
	if len(parts) != 3 {
		return false
	}
	sessionID, expText, sig := parts[0], parts[1], parts[2]
	parsedID, err := util.Parse(sessionID)
	if err != nil || parsedID.IsZero() || parsedID != session.ID {
		return false
	}
	var exp int64
	if _, err := fmt.Sscanf(expText, "%d", &exp); err != nil || time.Now().UTC().Unix() > exp {
		return false
	}
	expected := a.csrfSignature(sessionID + ":" + expText)
	return subtle.ConstantTimeCompare([]byte(sig), []byte(expected)) == 1
}

func (a *Authenticator) NewCSRFToken(sessionID util.UUID) string {
	exp := time.Now().UTC().Add(csrfTTL).Unix()
	payload := fmt.Sprintf("%s:%d", sessionID, exp)
	return payload + ":" + a.csrfSignature(payload)
}

func (a *Authenticator) csrfSignature(payload string) string {
	mac := hmac.New(sha256.New, a.csrfSecret)
	_, _ = mac.Write([]byte(payload))
	return hex.EncodeToString(mac.Sum(nil))
}

func ValidateAdminPassword(login, password string) error {
	password = strings.TrimSpace(password)
	if len(password) < passwordMinLength {
		return fmt.Errorf("password must be at least %d characters", passwordMinLength)
	}
	lower := strings.ToLower(password)
	if weakPasswords[lower] || strings.EqualFold(strings.TrimSpace(login), password) {
		return errors.New("password is too weak")
	}
	if !hasRequiredPasswordComposition(password) {
		return errors.New("password must include at least one letter, one digit, and one symbol")
	}
	return nil
}

func hasRequiredPasswordComposition(password string) bool {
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

type principalContextKey struct{}

func WithPrincipal(ctx context.Context, principal Principal) context.Context {
	ctx = actor.WithContext(ctx, actor.Actor{Name: principal.Name, IdentityID: principal.IdentityID})
	return context.WithValue(ctx, principalContextKey{}, principal)
}

func PrincipalFromContext(ctx context.Context) (Principal, bool) {
	principal, ok := ctx.Value(principalContextKey{}).(Principal)
	return principal, ok
}

func PermissionsForRole(role Role) []Permission {
	switch role {
	case RoleOwner:
		return []Permission{PermissionAdminRead, PermissionUsersWrite, PermissionNodesWrite, PermissionAccessWrite, PermissionTokensWrite, PermissionProvisionWrite, PermissionAuditRead, PermissionSettingsWrite}
	case RoleAdmin:
		return []Permission{PermissionAdminRead, PermissionUsersWrite, PermissionNodesWrite, PermissionAccessWrite, PermissionTokensWrite, PermissionProvisionWrite, PermissionAuditRead}
	case RoleViewer:
		return []Permission{PermissionAdminRead, PermissionAuditRead}
	default:
		return nil
	}
}

func HasPermission(principal Principal, permission Permission) bool {
	for _, item := range principal.Permissions {
		if item == permission {
			return true
		}
	}
	return false
}

func Authorize(ctx context.Context, permission Permission) (Principal, bool) {
	principal, ok := PrincipalFromContext(ctx)
	if !ok {
		return Principal{}, false
	}
	if !HasPermission(principal, permission) {
		return Principal{}, false
	}
	return principal, true
}

func (a *Authenticator) SessionTTL() time.Duration { return a.sessionTTL }
