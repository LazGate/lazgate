package store

import (
	"errors"
	"time"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/encryption"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
)

type SecureStore struct {
	inner *SQLStore
	box   *encryption.Cipher
}

func WrapSecrets(inner *SQLStore, key string) (*SecureStore, error) {
	box, err := encryption.New(key)
	if err != nil {
		return nil, err
	}
	if inner == nil {
		return nil, errors.New("SQL storage is required")
	}
	inner.tokenBox = box
	return &SecureStore{inner: inner, box: box}, nil
}
func (s *SecureStore) Close() error { return s.inner.Close() }
func (s *SecureStore) encrypt(value *string) error {
	raw, err := s.box.Encrypt([]byte(*value))
	if err != nil {
		return err
	}
	*value = string(raw)
	return nil
}
func (s *SecureStore) decrypt(value *string) error {
	if s.box == nil {
		return nil
	}
	raw, err := s.box.Decrypt([]byte(*value))
	if err != nil {
		return err
	}
	*value = string(raw)
	return nil
}
func (s *SecureStore) encryptConfig(c *model.IssuedConfig) error { return s.encrypt(&c.Config) }
func (s *SecureStore) decryptConfig(c *model.IssuedConfig) error { return s.decrypt(&c.Config) }

func (s *SecureStore) CreateAuthIdentity(identity model.AuthIdentity) (model.AuthIdentity, error) {
	return s.inner.CreateAuthIdentity(identity)
}
func (s *SecureStore) GetAuthIdentity(id util.UUID) (model.AuthIdentity, error) {
	return s.inner.GetAuthIdentity(id)
}
func (s *SecureStore) UpdateAuthIdentity(identity model.AuthIdentity) (model.AuthIdentity, error) {
	return s.inner.UpdateAuthIdentity(identity)
}
func (s *SecureStore) ListAdminIdentityProfiles() []model.AdminIdentityProfile {
	return s.inner.ListAdminIdentityProfiles()
}
func (s *SecureStore) FindActiveAdminIdentityByLogin(login string) (model.AuthIdentity, error) {
	return s.inner.FindActiveAdminIdentityByLogin(login)
}
func (s *SecureStore) FindActiveUserIdentityByUserID(userID util.UUID) (model.AuthIdentity, error) {
	return s.inner.FindActiveUserIdentityByUserID(userID)
}
func (s *SecureStore) CreateAdminInvite(invite model.AdminInvite) (model.AdminInvite, error) {
	return s.inner.CreateAdminInvite(invite)
}
func (s *SecureStore) ListAdminInvites() []model.AdminInvite {
	return s.inner.ListAdminInvites()
}
func (s *SecureStore) GetAdminInvite(id util.UUID) (model.AdminInvite, error) {
	return s.inner.GetAdminInvite(id)
}
func (s *SecureStore) GetAdminInviteByTokenHash(tokenHash digest.SHA256) (model.AdminInvite, error) {
	return s.inner.GetAdminInviteByTokenHash(tokenHash)
}
func (s *SecureStore) FindActiveSystemOwnerInvite(now time.Time) (model.AdminInvite, error) {
	return s.inner.FindActiveSystemOwnerInvite(now)
}
func (s *SecureStore) MarkAdminInviteUsed(inviteID util.UUID, identityID util.UUID) (model.AdminInvite, error) {
	return s.inner.MarkAdminInviteUsed(inviteID, identityID)
}
func (s *SecureStore) RevokeAdminInvite(inviteID util.UUID) (model.AdminInvite, error) {
	return s.inner.RevokeAdminInvite(inviteID)
}
func (s *SecureStore) CreateAuthCredential(credential model.AuthCredential) (model.AuthCredential, error) {
	return s.inner.CreateAuthCredential(credential)
}
func (s *SecureStore) UpdateAuthCredential(credential model.AuthCredential) (model.AuthCredential, error) {
	return s.inner.UpdateAuthCredential(credential)
}
func (s *SecureStore) GetAuthCredential(identityID util.UUID, credentialType model.AuthCredentialType) (model.AuthCredential, error) {
	return s.inner.GetAuthCredential(identityID, credentialType)
}
func (s *SecureStore) CreateAuthSession(session model.AuthSession) (model.AuthSession, error) {
	return s.inner.CreateAuthSession(session)
}
func (s *SecureStore) GetAuthSessionByTokenHash(tokenHash digest.SHA256) (model.AuthSession, error) {
	return s.inner.GetAuthSessionByTokenHash(tokenHash)
}
func (s *SecureStore) GetActiveAuthSessionByTokenHash(tokenHash digest.SHA256) (model.AuthSession, error) {
	return s.inner.GetActiveAuthSessionByTokenHash(tokenHash)
}
func (s *SecureStore) GetActiveAuthSessionByRefreshHash(refreshHash digest.SHA256) (model.AuthSession, error) {
	return s.inner.GetActiveAuthSessionByRefreshHash(refreshHash)
}
func (s *SecureStore) GetAuthSessionByRefreshHashForRotation(refreshHash digest.SHA256, graceWindow time.Duration) (model.AuthSession, error) {
	return s.inner.GetAuthSessionByRefreshHashForRotation(refreshHash, graceWindow)
}
func (s *SecureStore) RotateAuthRefreshToken(oldRefreshHash digest.SHA256, tokenHash digest.SHA256, expiresAt time.Time, refreshHash digest.SHA256, refreshExpiresAt time.Time, graceWindow time.Duration) (model.RefreshTokenRotation, error) {
	return s.inner.RotateAuthRefreshToken(oldRefreshHash, tokenHash, expiresAt, refreshHash, refreshExpiresAt, graceWindow)
}
func (s *SecureStore) UpdateAuthSessionTokens(sessionID util.UUID, tokenHash digest.SHA256, expiresAt time.Time, refreshHash digest.SHA256, refreshExpiresAt time.Time) (model.AuthSession, error) {
	return s.inner.UpdateAuthSessionTokens(sessionID, tokenHash, expiresAt, refreshHash, refreshExpiresAt)
}
func (s *SecureStore) UpdateAuthSessionPresence(sessionID util.UUID, lastSeenAt time.Time, onlineUntil time.Time) (model.AuthSession, error) {
	return s.inner.UpdateAuthSessionPresence(sessionID, lastSeenAt, onlineUntil)
}
func (s *SecureStore) LockAdminAuth() func() { return s.inner.LockAdminAuth() }

func (s *SecureStore) SetAdminPassword(id util.UUID, hash string, mustChange bool, keep util.UUID) error {
	return s.inner.SetAdminPassword(id, hash, mustChange, keep)
}

func (s *SecureStore) RevokeAuthSessionsByIdentityID(identityID util.UUID) error {
	return s.inner.RevokeAuthSessionsByIdentityID(identityID)
}
func (s *SecureStore) RevokeOtherAuthSessionsByIdentityID(identityID util.UUID, keepSessionID util.UUID) error {
	return s.inner.RevokeOtherAuthSessionsByIdentityID(identityID, keepSessionID)
}
func (s *SecureStore) CreateAuthRecoveryCode(code model.AuthRecoveryCode) (model.AuthRecoveryCode, error) {
	return s.inner.CreateAuthRecoveryCode(code)
}
func (s *SecureStore) ListAuthRecoveryCodes(identityID util.UUID) []model.AuthRecoveryCode {
	return s.inner.ListAuthRecoveryCodes(identityID)
}
func (s *SecureStore) MarkAuthRecoveryCodeUsed(id util.UUID) (model.AuthRecoveryCode, error) {
	return s.inner.MarkAuthRecoveryCodeUsed(id)
}
func (s *SecureStore) CreateAdminProfile(profile model.AdminProfile) (model.AdminProfile, error) {
	return s.inner.CreateAdminProfile(profile)
}
func (s *SecureStore) GetAdminProfile(identityID util.UUID) (model.AdminProfile, error) {
	return s.inner.GetAdminProfile(identityID)
}
func (s *SecureStore) UpdateAdminProfile(profile model.AdminProfile) (model.AdminProfile, error) {
	return s.inner.UpdateAdminProfile(profile)
}

func (s *SecureStore) CreatePolicyTag(tag model.PolicyTag) (model.PolicyTag, error) {
	return s.inner.CreatePolicyTag(tag)
}
func (s *SecureStore) ListPolicyTags() []model.PolicyTag { return s.inner.ListPolicyTags() }
func (s *SecureStore) AssignPolicyTag(tag model.UserPolicyTag) (model.UserPolicyTag, error) {
	return s.inner.AssignPolicyTag(tag)
}
func (s *SecureStore) ListUserPolicyTags(userID util.UUID) []model.UserPolicyTag {
	return s.inner.ListUserPolicyTags(userID)
}

func (s *SecureStore) CreateShortLink(link model.ShortLink) (model.ShortLink, error) {
	return s.inner.CreateShortLink(link)
}
func (s *SecureStore) GetShortLink(id accesstoken.Token) (model.ShortLink, error) {
	return s.inner.GetShortLink(id)
}
func (s *SecureStore) GetShortLinkByTokenProfile(tokenID util.UUID, profile string) (model.ShortLink, error) {
	return s.inner.GetShortLinkByTokenProfile(tokenID, profile)
}

func (s *SecureStore) CreateAuditLog(log model.AuditLog) (model.AuditLog, error) {
	return s.inner.CreateAuditLog(log)
}
func (s *SecureStore) ListAuditLogs() []model.AuditLog { return s.inner.ListAuditLogs() }

func (s *SecureStore) GetAuditLog(id util.UUID) (model.AuditLog, error) {
	return s.inner.GetAuditLog(id)
}

func (s *SecureStore) QueryAuditLogs(q model.AuditQuery) ([]model.AuditLog, error) {
	return s.inner.QueryAuditLogs(q)
}
func (s *SecureStore) GetApplicationSettings() (model.ApplicationSettings, error) {
	return s.inner.GetApplicationSettings()
}
func (s *SecureStore) SaveApplicationSettings(v model.ApplicationSettings) error {
	return s.inner.SaveApplicationSettings(v)
}
func (s *SecureStore) SaveAccessPolicy(v model.PolicyTag, users []util.UUID) (model.PolicyTag, error) {
	return s.inner.SaveAccessPolicy(v, users)
}
func (s *SecureStore) DeleteAccessPolicy(id util.UUID) error {
	return s.inner.DeleteAccessPolicy(id)
}
func (s *SecureStore) ListPolicyAssignments() ([]model.UserPolicyTag, error) {
	return s.inner.ListPolicyAssignments()
}

func (s *SecureStore) SessionStreams() *sessionstreams.Registry { return s.inner.SessionStreams() }
