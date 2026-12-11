package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

func TestAdminPasswordResetAtomicity(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenSQLiteWithAuth(filepath.Join(dir, "main.db"), filepath.Join(dir, "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	identity, err := s.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.CreateAuthCredential(model.AuthCredential{IdentityID: identity.ID, Type: model.AuthCredentialTypePassword, SecretHash: "old", Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	session, err := s.CreateAuthSession(model.AuthSession{IdentityID: identity.ID, TokenHash: testHash("access"), RefreshTokenHash: testHash("refresh"), ExpiresAt: time.Now().Add(time.Hour), RefreshExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	held, err := s.CreateAuthSession(model.AuthSession{IdentityID: identity.ID, TokenHash: testHash("change"), Status: model.StatusHeld, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := s.SessionStreams().Register(context.Background(), s.SessionStreams().Lookup(session.ID, session.TokenHash), session.TokenHash, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if _, err = s.authExec(`create trigger fail_revoke before update on auth_refresh_tokens begin select raise(abort,'injected revoke failure'); end`); err != nil {
		t.Fatal(err)
	}
	reset := func() error {
		unlock := s.LockAdminAuth()
		defer unlock()
		return s.SetAdminPassword(identity.ID, "new", true, util.UUID{})
	}
	if err = reset(); err == nil {
		t.Fatal("expected rollback")
	}
	credential, _ := s.GetAuthCredential(identity.ID, model.AuthCredentialTypePassword)
	unchanged, _ := s.GetAuthIdentity(identity.ID)
	if credential.SecretHash != "old" || unchanged.MustChangePassword || !stream.Open() {
		t.Fatal("failed reset changed password, flag or stream")
	}
	if _, err = s.GetActiveAuthSessionByTokenHash(session.TokenHash); err != nil {
		t.Fatal("failed reset revoked session", err)
	}
	if _, err = s.GetActiveAuthSessionByRefreshHash(session.RefreshTokenHash); err != nil {
		t.Fatal("failed reset revoked refresh", err)
	}
	if _, err = s.authExec(`drop trigger fail_revoke`); err != nil {
		t.Fatal(err)
	}
	if err = reset(); err != nil {
		t.Fatal(err)
	}
	credential, _ = s.GetAuthCredential(identity.ID, model.AuthCredentialTypePassword)
	changed, _ := s.GetAuthIdentity(identity.ID)
	if credential.SecretHash != "new" || !changed.MustChangePassword || stream.Open() {
		t.Fatal("reset incomplete")
	}
	if _, err = s.GetActiveAuthSessionByRefreshHash(session.RefreshTokenHash); err == nil {
		t.Fatal("refresh survived")
	}
	previous, err := s.GetAuthSessionByTokenHash(held.TokenHash)
	if err != nil || previous.Status != model.StatusDeleted {
		t.Fatal("previous password-change session survived", err)
	}
	if _, err = s.SessionStreams().Register(context.Background(), s.SessionStreams().Lookup(session.ID, session.TokenHash), session.TokenHash, nil); err == nil {
		t.Fatal("revoked session registered")
	}
}

func TestRecoveryRollsBackWhenSessionRevocationFails(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenSQLiteWithAuth(filepath.Join(dir, "main.db"), filepath.Join(dir, "auth.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindUser, UserID: util.New(), Login: "recovery-test"})
	if err != nil {
		t.Fatal(err)
	}
	code, next := testHash("original"), testHash("new")
	if _, err := st.SetInitialUserPassword(recoverySession(id.ID), "original verifier", code); err != nil {
		t.Fatal(err)
	}
	session, err := st.CreateAuthSession(model.AuthSession{IdentityID: id.ID, TokenHash: testHash("access"), RefreshTokenHash: testHash("refresh"), ExpiresAt: time.Now().Add(time.Hour), RefreshExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.authExec("create trigger fail_revoke before update on auth_sessions begin select raise(abort,'injected failure'); end")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecoverUserPassword(recoverySession(id.ID), code, next, "new verifier"); err == nil {
		t.Fatal("failed revocation reported success")
	}
	if err := st.IssueRecoveryCode(id.ID, next); err == nil {
		t.Fatal("issued code without revocation")
	}
	credential, err := st.GetAuthCredential(id.ID, model.AuthCredentialTypePassword)
	if err != nil || credential.SecretHash != "original verifier" {
		t.Fatalf("password changed on rollback: %v", err)
	}
	if _, err := st.GetActiveAuthSessionByTokenHash(session.TokenHash); err != nil {
		t.Fatal(err)
	}
	if _, err := st.authExec("drop trigger fail_revoke"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecoverUserPassword(recoverySession(id.ID), next, testHash("unexpected"), "wrong"); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatalf("unissued replacement usable: %v", err)
	}
	if _, err := st.RecoverUserPassword(recoverySession(id.ID), code, next, "new verifier"); err != nil {
		t.Fatalf("could not retry original code: %v", err)
	}
}
