package store

import (
	"strings"
	"testing"
	"time"

	digest "laz/internal/common/digest"
	"laz/internal/server/common/encryption"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestCertificateFingerprintBinaryStorage(t *testing.T) {
	testCertificateFingerprintBinaryStorage(t, openTargetSQLite(t))
}

func testCertificateFingerprintBinaryStorage(t *testing.T, s *SQLStore) {
	t.Helper()
	node := mustCreateNode(t, s, model.NodeTypeNativeHy2, "fingerprint-node")
	instance, err := s.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.99"})
	if err != nil {
		t.Fatal(err)
	}
	fingerprint := digest.Sum256([]byte("certificate DER fixture"))
	installation, err := s.CreateAgentInstallation(model.AgentInstallation{NodeInstanceID: instance.ID, AgentType: "hysteria2", CertificateFingerprintSHA256: fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := s.GetActiveAgentInstallationByCertificateFingerprint(fingerprint)
	if err != nil || loaded.ID != installation.ID || loaded.CertificateFingerprintSHA256 != fingerprint {
		t.Fatal(loaded, err)
	}
	record, err := s.LookupActiveAgentInstallation(fingerprint)
	if err != nil || record.ID != installation.ID || record.NodeID != node.ID {
		t.Fatal(record, err)
	}
	var raw []byte
	if err = s.queryRow(`select certificate_fingerprint_sha256 from agent_installations where id=?`, installation.ID).Scan(&raw); err != nil || len(raw) != 32 || digest.SHA256(raw) != fingerprint {
		t.Fatal(raw, err)
	}
	if s.dialect == "sqlite" {
		var storageType string
		if err = s.queryRow(`select typeof(certificate_fingerprint_sha256) from agent_installations where id=?`, installation.ID).Scan(&storageType); err != nil || storageType != "blob" {
			t.Fatal(storageType, err)
		}
		if _, err = s.exec(`update agent_installations set certificate_fingerprint_sha256=? where id=?`, fingerprint.String(), installation.ID); err == nil {
			t.Fatal("text fingerprint accepted")
		}
	}
	if _, err = s.CreateAgentInstallation(model.AgentInstallation{NodeInstanceID: instance.ID, AgentType: "hysteria2"}); err == nil {
		t.Fatal("zero fingerprint accepted")
	}
}

func TestUUIDAndSecretStorageRepresentations(t *testing.T) {
	s, err := OpenSQLiteWithAuth(t.TempDir()+"/main.db", t.TempDir()+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	u := mustCreateUser(t, s, "binary-user")
	var kind string
	var size int
	if err := s.queryRow(`select typeof(id),length(id) from users where id=?`, u.ID).Scan(&kind, &size); err != nil || kind != "blob" || size != 16 {
		t.Fatalf("UUID storage: %s %d %v", kind, size, err)
	}
	if _, err := s.exec(`update users set id=? where id=?`, u.ID.String(), u.ID); err == nil {
		t.Fatal("text UUID accepted by binary UUID column")
	}
	if _, err := s.exec(`update users set id=? where id=?`, []byte{1}, u.ID); err == nil {
		t.Fatal("short binary UUID accepted")
	}
	token := testToken("stored-token")
	input := model.UserPortalToken{UserID: u.ID, Token: token, TokenHash: token.Hash()}
	if _, err := s.CreateUserPortalToken(input); err == nil {
		t.Fatal("token persisted without encryption key")
	}
	wrapped, err := WrapSecrets(s, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	created, err := wrapped.CreateUserPortalToken(input)
	if err != nil {
		t.Fatal(err)
	}
	var encrypted string
	if err = s.queryRow(`select token_encrypted,typeof(token_hash),length(token_hash) from user_portal_tokens where id=?`, created.ID).Scan(&encrypted, &kind, &size); err != nil || !strings.HasPrefix(encrypted, encryption.Prefix) || kind != "blob" || size != 32 {
		t.Fatalf("secret storage: %q %s %d %v", encrypted, kind, size, err)
	}
	loaded, err := wrapped.GetUserPortalTokenByHash(token.Hash())
	if err != nil || loaded.Token != token || loaded.ID != created.ID {
		t.Fatal(loaded, err)
	}
	identityRecord, err := s.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "binary-admin"})
	if err != nil {
		t.Fatal(err)
	}
	if !identityRecord.UserID.IsZero() {
		t.Fatal("absent user ID must remain zero")
	}
	loadedIdentity, err := s.GetAuthIdentity(identityRecord.ID)
	if err != nil || loadedIdentity.UserID != (util.UUID{}) {
		t.Fatal(loadedIdentity, err)
	}
	credential, err := s.CreateAuthCredential(model.AuthCredential{IdentityID: identityRecord.ID, Type: model.AuthCredentialTypePassword, SecretHash: "$argon2id$algorithm-specific"})
	if err != nil {
		t.Fatal(err)
	}
	loadedCredential, err := s.GetAuthCredential(identityRecord.ID, credential.Type)
	if err != nil || loadedCredential.SecretHash != credential.SecretHash {
		t.Fatal(loadedCredential, err)
	}
	expires := time.Now().Add(time.Hour)
	invite, err := s.CreateAdminInvite(model.AdminInvite{TokenHash: testHash("invite"), CodeHash: testHash("code"), Role: model.AdminRoleOwner, ExpiresAt: expires})
	if err != nil {
		t.Fatal(err)
	}
	loadedInvite, err := s.GetAdminInviteByTokenHash(invite.TokenHash)
	if err != nil || loadedInvite.ID != invite.ID || !loadedInvite.InvitedByIdentityID.IsZero() || !loadedInvite.UsedByIdentityID.IsZero() {
		t.Fatal(loadedInvite, err)
	}
	session, err := s.CreateAuthSession(model.AuthSession{IdentityID: identityRecord.ID, TokenHash: testHash("access"), RefreshTokenHash: testHash("refresh"), ExpiresAt: expires, RefreshExpiresAt: expires, RefreshAbsoluteUntil: expires})
	if err != nil {
		t.Fatal(err)
	}
	rotation, err := s.RotateAuthRefreshToken(session.RefreshTokenHash, testHash("next-access"), expires, testHash("next-refresh"), expires, time.Minute)
	if err != nil || rotation.Session.ID != session.ID || rotation.RefreshToken.FamilyID.IsZero() {
		t.Fatal(rotation, err)
	}
	if err = s.authQueryRow(`select typeof(id),length(token_hash) from auth_sessions where id=?`, session.ID).Scan(&kind, &size); err != nil || kind != "blob" || size != 32 {
		t.Fatal(kind, size, err)
	}
	if err = s.RevokeAuthSessionsByIdentityID(identityRecord.ID); err != nil {
		t.Fatal(err)
	}
	node := mustCreateNode(t, s, model.NodeTypeNativeHy2, "short-link-node")
	bundle, err := s.CreateConnectionBundle(testHysteriaBundle(u.ID, node.ID, "short-link-connection"))
	if err != nil {
		t.Fatal(err)
	}
	subscription, err := wrapped.CreateConnectionSubscriptionToken(model.ConnectionSubscriptionToken{ConnectionID: bundle.Connection.ID, Token: token, TokenHash: token.Hash()})
	if err != nil {
		t.Fatal(err)
	}
	link, err := s.CreateShortLink(model.ShortLink{SubscriptionTokenID: subscription.ID, Profile: "default", EncryptedURL: "link"})
	if err != nil || link.ID.IsZero() {
		t.Fatal(link, err)
	}
	loadedLink, err := s.GetShortLink(link.ID)
	if err != nil || loadedLink.ID != link.ID {
		t.Fatal(loadedLink, err)
	}
	if err = s.queryRow(`select typeof(id),length(id) from short_links where id=?`, link.ID).Scan(&kind, &size); err != nil || kind != "blob" || size != 32 {
		t.Fatal(kind, size, err)
	}
}
