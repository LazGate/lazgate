package client

import (
	"context"
	"laz/internal/common/digest"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
	"testing"
	"time"
)

func TestExpiredAccessDoesNotRevokeSessionOrStreams(t *testing.T) {
	dir := t.TempDir()
	st, err := store.OpenSQLiteWithAuth(dir+"/main.db", dir+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.CreateUser(model.User{Username: "session-lifetime", DisplayName: "Session lifetime"})
	if err != nil {
		t.Fatal(err)
	}
	identity, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindUser, UserID: user.ID, Login: "session-lifetime"})
	if err != nil {
		t.Fatal(err)
	}
	session, err := st.CreateAuthSession(model.AuthSession{IdentityID: identity.ID, UserID: user.ID, TokenHash: digest.SHA256{1}, RefreshTokenHash: digest.SHA256{2}, ExpiresAt: time.Now().Add(time.Hour), RefreshExpiresAt: time.Now().Add(2 * time.Hour), RefreshAbsoluteUntil: time.Now().Add(3 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	info := st.SessionStreams().Lookup(session.ID, session.TokenHash)
	stream, err := st.SessionStreams().Register(context.Background(), info, session.TokenHash, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	session, err = st.UpdateAuthSessionTokens(session.ID, session.TokenHash, time.Now().Add(-time.Second), session.RefreshTokenHash, session.RefreshExpiresAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := NewAuth(st).StrongContextFromSession(session); ok {
		t.Fatal("expired access accepted")
	}
	if !stream.Open() || st.SessionStreams().Lookup(session.ID, session.TokenHash) != info {
		t.Fatal("expired access closed session or stream")
	}
	if _, err := st.GetActiveAuthSessionByTokenHash(session.TokenHash); err != nil {
		t.Fatal("expired access revoked session", err)
	}
}

func TestRevokedSessionCannotReplaceNewRecoveryCode(t *testing.T) {
	dir := t.TempDir()
	st, err := store.OpenSQLiteWithAuth(dir+"/main.db", dir+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.CreateUser(model.User{Username: "recovery-test"})
	if err != nil {
		t.Fatal(err)
	}
	auth := NewAuth(st)
	_, initial, session, err := auth.SetupStrongUser(user, "First-test-123!")
	if err != nil {
		t.Fatal(err)
	}
	ctx, ok := auth.StrongContextFromSession(session)
	if !ok {
		t.Fatal("setup did not publish its session")
	}
	rotated, err := auth.RotateRecoveryCode(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.RotateRecoveryCode(ctx); err == nil {
		t.Fatal("revoked session issued another code")
	}
	if _, _, err := auth.RecoverStrongUser(user, initial, "Second-test-123!"); err == nil {
		t.Fatal("initial code survived rotation")
	}
	if _, _, err := auth.RecoverStrongUser(user, rotated, "Second-test-123!"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := auth.RecoverStrongUser(user, rotated, "Third-test-123!"); err == nil {
		t.Fatal("rotated code worked twice")
	}
}
