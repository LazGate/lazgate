package store

import (
	"context"
	"database/sql"
	"errors"
	"laz/internal/common/digest"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
	"laz/internal/server/common/storageerrors"
	"os"
	"testing"
	"time"
)

func TestSessionStreamRevocation(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenSQLiteWithAuth(dir+"/main.db", dir+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	testSessionStreamRevocation(t, st)
	t.Run("UserRecovery", func(t *testing.T) { testUserRecovery(t, st) })
}
func testSessionStreamRevocation(t *testing.T, st *SQLStore) {
	identity, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "stream-revocation-" + util.New().String()})
	if err != nil {
		t.Fatal(err)
	}
	create := func() model.AuthSession {
		session, err := st.CreateAuthSession(model.AuthSession{IdentityID: identity.ID, TokenHash: testHash(util.New().String()), RefreshTokenHash: testHash(util.New().String()), ExpiresAt: time.Now().Add(time.Hour), RefreshExpiresAt: time.Now().Add(time.Hour), RefreshAbsoluteUntil: time.Now().Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		return session
	}
	attach := func(session model.AuthSession) *sessionstreams.Stream {
		stream, err := st.SessionStreams().Register(context.Background(), st.SessionStreams().Lookup(session.ID, session.TokenHash), session.TokenHash, nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(stream.Close)
		return stream
	}
	keep, other := create(), create()
	kept, closed := attach(keep), attach(other)
	if err := st.RevokeOtherAuthSessionsByIdentityID(identity.ID, keep.ID); err != nil {
		t.Fatal(err)
	}
	if !kept.Open() || closed.Open() {
		t.Fatal("wrong streams revoked")
	}
	if _, err := st.GetActiveAuthSessionByTokenHash(keep.TokenHash); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetActiveAuthSessionByTokenHash(other.TokenHash); err == nil {
		t.Fatal("session still active")
	}
	if err := st.RevokeAuthSessionsByIdentityID(identity.ID); err != nil {
		t.Fatal(err)
	}
	if kept.Open() {
		t.Fatal("logout did not close stream")
	}

	current := create()
	rotatedStream := attach(current)
	oldInfo := st.SessionStreams().Lookup(current.ID, current.TokenHash)
	expires := time.Now().Add(time.Hour)
	rotated, err := st.RotateAuthRefreshToken(current.RefreshTokenHash, testHash(util.New().String()), expires, testHash(util.New().String()), expires, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if !rotatedStream.Open() || st.SessionStreams().Lookup(current.ID, rotated.Session.TokenHash) != oldInfo {
		t.Fatal("rotation replaced session or closed stream")
	}
	fresh := attach(rotated.Session)
	if _, err := st.RotateAuthRefreshToken(current.RefreshTokenHash, testHash(util.New().String()), expires, testHash(util.New().String()), expires, time.Minute); err != nil {
		t.Fatal(err)
	}
	if !fresh.Open() || st.SessionStreams().Lookup(current.ID, rotated.Session.TokenHash) != oldInfo {
		t.Fatal("grace reuse changed session or closed current stream")
	}
	if _, err := st.RotateAuthRefreshToken(current.RefreshTokenHash, testHash(util.New().String()), expires, testHash(util.New().String()), expires, -time.Minute); err == nil {
		t.Fatal("reuse should fail")
	}
	if fresh.Open() {
		t.Fatal("token reuse left stream open")
	}

	// A concurrent token update must not republish a revoked session.
	for i := 0; i < 10; i++ {
		candidate := create()
		updatedHash := testHash(util.New().String())
		done := make(chan error, 1)
		go func() {
			_, err := st.UpdateAuthSessionTokens(candidate.ID, updatedHash, expires, testHash(util.New().String()), expires)
			done <- err
		}()
		if err := st.RevokeAuthSessionsByIdentityID(identity.ID); err != nil {
			t.Fatal(err)
		}
		if err := <-done; err != nil && err != storageerrors.ErrNotFound {
			t.Fatal(err)
		}
		if st.SessionStreams().Lookup(candidate.ID, updatedHash) != nil {
			t.Fatal("token update restored revoked session")
		}
		if _, err := st.GetActiveAuthSessionByTokenHash(updatedHash); err == nil {
			t.Fatal("revoked session still active")
		}
	}

	for _, absolute := range []bool{false, true} {
		at := time.Now()
		deadline := at.Add(150 * time.Millisecond)
		session := model.AuthSession{IdentityID: identity.ID, TokenHash: testHash(util.New().String()), RefreshTokenHash: testHash(util.New().String()), ExpiresAt: at.Add(-time.Second), RefreshExpiresAt: at.Add(time.Hour), RefreshAbsoluteUntil: at.Add(2 * time.Hour)}
		if absolute {
			session.RefreshAbsoluteUntil = deadline
		} else {
			session.RefreshExpiresAt = deadline
		}
		session, err = st.CreateAuthSession(session)
		if err != nil {
			t.Fatal(err)
		}
		info := st.SessionStreams().Lookup(session.ID, session.TokenHash)
		if info == nil {
			t.Fatal("expired access prevented live session registration")
		}
		// A new access can be issued while refresh is still valid, without replacing info.
		renewed, err := st.RotateAuthRefreshToken(session.RefreshTokenHash, testHash(util.New().String()), at.Add(time.Hour), testHash(util.New().String()), session.RefreshExpiresAt, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		if st.SessionStreams().Lookup(session.ID, renewed.Session.TokenHash) != info {
			t.Fatal("refresh after access expiry replaced session")
		}
		stream := attach(renewed.Session)
		limit := time.Now().Add(2 * time.Second)
		for stream.Open() && time.Now().Before(limit) {
			time.Sleep(5 * time.Millisecond)
		}
		if stream.Open() {
			t.Fatal("refresh deadline did not close stream")
		}
		// Wait for physical close/DB commit to finish, then verify the session cannot renew.
		for st.SessionStreams().Lookup(session.ID, renewed.Session.TokenHash) != nil && time.Now().Before(limit) {
			time.Sleep(5 * time.Millisecond)
		}
		if _, err := st.GetActiveAuthSessionByTokenHash(renewed.Session.TokenHash); err != storageerrors.ErrNotFound {
			t.Fatal("expired session remained active", err)
		}
		if _, err := st.RotateAuthRefreshToken(renewed.Session.RefreshTokenHash, testHash(util.New().String()), at.Add(time.Hour), testHash(util.New().String()), at.Add(time.Hour), time.Minute); err != storageerrors.ErrNotFound {
			t.Fatal("late refresh revived expired session", err)
		}
	}

	session := create()
	disabled := attach(session)
	identity.Status = model.StatusDeleted
	profile, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: identity.ID, Role: model.AdminRoleAdmin, Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	wrong := profile
	wrong.ID = util.New()
	if _, err := st.SaveAdministrator(identity, wrong); err == nil {
		t.Fatal("missing profile accepted")
	}
	stored, err := st.GetAuthIdentity(identity.ID)
	if err != nil || stored.Status != model.StatusActive || !disabled.Open() {
		t.Fatalf("failed edit changed identity or live stream: %v", err)
	}
	if _, err := st.SaveAdministrator(identity, profile); err != nil {
		t.Fatal(err)
	}
	if disabled.Open() {
		t.Fatal("identity revocation left stream open")
	}
}

func TestPostgresSessionStreamRevocation(t *testing.T) {
	base := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("LAZ_TEST_POSTGRES_URL required")
	}
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mainSchema, authSchema := util.New().String(), util.New().String()
	for _, schema := range []string{mainSchema, authSchema} {
		if _, err := db.Exec("create schema " + quotePostgresIdentifier(schema)); err != nil {
			t.Fatal(err)
		}
		defer db.Exec("drop schema " + quotePostgresIdentifier(schema) + " cascade")
	}
	st, err := OpenPostgresWithAuth(postgresURLWithSchema(t, base, mainSchema), postgresURLWithSchema(t, base, authSchema))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	testSessionStreamRevocation(t, st)
	t.Run("UserRecovery", func(t *testing.T) { testUserRecovery(t, st) })
}

func TestSessionStreamsRestoreAtStartup(t *testing.T) {
	dir := t.TempDir()
	main, auth := dir+"/main.db", dir+"/auth.db"
	st, err := OpenSQLiteWithAuth(main, auth)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "restore-stream"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: identity.ID, Role: model.AdminRoleOwner}); err != nil {
		t.Fatal(err)
	}
	session, err := st.CreateAuthSession(model.AuthSession{IdentityID: identity.ID, TokenHash: testHash("restore-stream"), ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	old := st.SessionStreams().Lookup(session.ID, session.TokenHash)
	if old == nil {
		t.Fatal("creation did not register session")
	}
	st.Close()
	st, err = OpenSQLiteWithAuth(main, auth)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	info := st.SessionStreams().Lookup(session.ID, session.TokenHash)
	if info == nil {
		t.Fatal("startup did not load active session")
	}
	stream, err := st.SessionStreams().Register(context.Background(), info, session.TokenHash, nil)
	if err != nil {
		t.Fatal(err)
	}
	stream.Close()
	if st.SessionStreams().Lookup(session.ID, session.TokenHash) != info {
		t.Fatal("last connection removed active session")
	}
	if _, err := st.SessionStreams().Register(context.Background(), old, session.TokenHash, nil); err == nil {
		t.Fatal("old process handle accepted")
	}
}

func recoverySession(id util.UUID) model.AuthSession {
	return model.AuthSession{IdentityID: id, TokenHash: testHash(util.New().String()), RefreshTokenHash: testHash(util.New().String()), ExpiresAt: time.Now().Add(time.Hour), RefreshExpiresAt: time.Now().Add(time.Hour)}
}

func testUserRecovery(t *testing.T, st *SQLStore) {
	identity, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindUser, UserID: util.New(), Login: "recovery-" + util.New().String()})
	if err != nil {
		t.Fatal(err)
	}
	id := identity.ID
	code := testHash("initial recovery code")
	// Fail the last insert (refresh token) after the credential and session inserts.
	occupied, err := st.CreateAuthSession(recoverySession(id))
	if err != nil {
		t.Fatal(err)
	}
	bad := recoverySession(id)
	bad.RefreshTokenHash = occupied.RefreshTokenHash
	if _, err := st.SetInitialUserPassword(bad, "undelivered verifier", testHash("undelivered")); err == nil {
		t.Fatal("expected session creation failure")
	}
	if _, err := st.GetAuthCredential(id, model.AuthCredentialTypePassword); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatalf("setup persisted a password after session failure: %v", err)
	}
	if _, err := st.GetAuthSessionByTokenHash(bad.TokenHash); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatalf("partial setup session: %v", err)
	}
	if _, err := st.SetInitialUserPassword(recoverySession(id), "first verifier", code); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SetInitialUserPassword(recoverySession(id), "other verifier", testHash("unissued")); err == nil {
		t.Fatal("second setup replaced the password")
	}
	session, err := st.CreateAuthSession(model.AuthSession{IdentityID: id, TokenHash: testHash(id.String()), RefreshTokenHash: testHash("refresh" + id.String()), ExpiresAt: time.Now().Add(time.Hour), RefreshExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	stream, err := st.SessionStreams().Register(t.Context(), st.SessionStreams().Lookup(session.ID, session.TokenHash), session.TokenHash, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	if _, err := st.RecoverUserPassword(recoverySession(id), testHash("unissued"), testHash("unused"), "wrong"); !errors.Is(err, storageerrors.ErrNotFound) || !stream.Open() {
		t.Fatalf("invalid code changed access: %v", err)
	}
	if _, err := st.RecoverUserPassword(bad, code, testHash("undelivered"), "undelivered verifier"); err == nil {
		t.Fatal("expected recovery session failure")
	}
	credBefore, err := st.GetAuthCredential(id, model.AuthCredentialTypePassword)
	if err != nil || credBefore.SecretHash != "first verifier" || !stream.Open() {
		t.Fatalf("session failure changed password or revoked access: %v", err)
	}
	if _, err := st.RecoverUserPassword(recoverySession(id), testHash("undelivered"), testHash("unused"), "wrong"); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatal("accepted undelivered code", err)
	}
	results := make(chan error, 2)
	next := testHash("replacement code")
	for range 2 {
		go func() {
			_, err := st.RecoverUserPassword(recoverySession(id), code, next, "second verifier")
			results <- err
		}()
	}
	first, second := <-results, <-results
	if !((first == nil && errors.Is(second, storageerrors.ErrNotFound)) || (second == nil && errors.Is(first, storageerrors.ErrNotFound))) {
		t.Fatalf("concurrent recovery: %v, %v", first, second)
	}
	cred, err := st.GetAuthCredential(id, model.AuthCredentialTypePassword)
	if err != nil || cred.SecretHash != "second verifier" || stream.Open() {
		t.Fatalf("recovery state inconsistent: %v", err)
	}
	if _, err := st.GetActiveAuthSessionByTokenHash(session.TokenHash); err == nil {
		t.Fatal("old session active")
	}
	// Older installations may already have several live codes for this identity.
	legacy := testHash("older still-active code")
	at := ts(now())
	if _, err := st.authExec("insert into auth_recovery_codes(id,identity_id,code_hash,status,created_at,updated_at) values(?,?,?,?,?,?)", util.New(), id, legacy, model.StatusActive, at, at); err != nil {
		t.Fatal(err)
	}
	rotated := testHash("rotated")
	if err := st.IssueRecoveryCode(id, rotated); err != nil {
		t.Fatal(err)
	}
	for _, old := range []digest.SHA256{legacy, next} {
		if _, err := st.RecoverUserPassword(recoverySession(id), old, testHash("unused"), "wrong"); !errors.Is(err, storageerrors.ErrNotFound) {
			t.Fatal("old code survived reset", err)
		}
	}
	if _, err := st.RecoverUserPassword(recoverySession(id), rotated, testHash("last code"), "third verifier"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecoverUserPassword(recoverySession(id), rotated, testHash("unused"), "wrong"); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatal("reset code worked twice", err)
	}

}
