package store

import (
	"context"
	"database/sql"
	"os"
	"testing"
	"time"

	"laz/internal/common/digest"
	"laz/internal/server/common/model"
)

func TestPostgresAuthCleanup(t *testing.T) {
	base := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("LAZ_TEST_POSTGRES_URL required")
	}
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	mainSchema, authSchema := NewID("main").String(), NewID("auth").String()
	for _, schema := range []string{mainSchema, authSchema} {
		if _, err = db.Exec("create schema " + quotePostgresIdentifier(schema)); err != nil {
			t.Fatal(err)
		}
		defer db.Exec("drop schema " + quotePostgresIdentifier(schema) + " cascade")
	}
	s, err := OpenPostgresWithAuth(postgresURLWithSchema(t, base, mainSchema), postgresURLWithSchema(t, base, authSchema))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	testAuthCleanupRetention(t, s)
}

func TestAuthCleanupRetention(t *testing.T) {
	s, err := OpenSQLiteWithAuth(t.TempDir()+"/main.db", t.TempDir()+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	testAuthCleanupRetention(t, s)
}

func testAuthCleanupRetention(t *testing.T, s *SQLStore) {
	at := time.Now().UTC().Truncate(time.Second).Add(100 * 24 * time.Hour)
	old := at.Add(-31 * 24 * time.Hour)
	recent := at.Add(-29 * 24 * time.Hour)
	future := at.Add(24 * time.Hour)
	for _, tc := range []struct {
		name                               string
		expiry, refresh, absolute, updated time.Time
		status                             model.Status
		remove                             bool
	}{
		{"expired", old, old, future, recent, model.StatusActive, true},
		{"access-only-expired", old, future, future, recent, model.StatusActive, false},
		{"absolute-expired", future, future, old, recent, model.StatusActive, true},
		{"recently-expired", old, recent, future, recent, model.StatusActive, false},
		{"revoked", future, future, future, old, model.StatusDeleted, true},
		{"recently-revoked", future, future, future, recent, model.StatusDeleted, false},
		{"no-refresh", old, time.Time{}, time.Time{}, recent, model.StatusHeld, true},
		{"no-expiry", time.Time{}, time.Time{}, time.Time{}, recent, model.StatusActive, false},
		{"boundary", old, at.Add(-AuthHistoryRetention), future, recent, model.StatusActive, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			session, err := s.CreateAuthSession(model.AuthSession{IdentityID: NewID("identity"), TokenHash: digest.Sum256([]byte(tc.name)), RefreshTokenHash: digest.Sum256([]byte("refresh-" + tc.name)), ExpiresAt: tc.expiry, RefreshExpiresAt: tc.refresh, RefreshAbsoluteUntil: tc.absolute, Status: tc.status})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = s.authExec(`update auth_sessions set updated_at=? where id=?`, ts(tc.updated), session.ID); err != nil {
				t.Fatal(err)
			}
			if _, err = s.authExec(`insert into auth_refresh_tokens(id, token_hash, session_id, identity_id, family_id, status, expires_at, created_at, updated_at)
				select ?, ?, session_id, identity_id, family_id, 'rotated', ?, created_at, updated_at from auth_refresh_tokens where session_id=?`,
				NewID("token"), digest.Sum256([]byte("rotated-"+tc.name)), ts(old), session.ID); err != nil {
				t.Fatal(err)
			}
			n, m, err := s.CleanupAuthSessionsBatch(context.Background(), at)
			if err != nil {
				t.Fatal(err)
			}
			want := 0
			if tc.remove {
				want = 1
			}
			if n != want || m != 2*want {
				t.Fatalf("deleted sessions/tokens %d/%d, want %d", n, m, want)
			}
			var count int
			if err = s.authQueryRow(`select count(*) from auth_refresh_tokens where session_id=?`, session.ID).Scan(&count); err != nil || count != 2*(1-want) {
				t.Fatalf("tokens %d: %v", count, err)
			}
		})
	}
}

func TestAuthCleanupBatchLimit(t *testing.T) {
	s, err := OpenSQLiteWithAuth(t.TempDir()+"/main.db", t.TempDir()+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	at := time.Now().Add(100 * 24 * time.Hour)
	for i := 0; i < authCleanupBatchSize+1; i++ {
		_, err := s.CreateAuthSession(model.AuthSession{IdentityID: NewID("identity"), TokenHash: digest.Sum256([]byte(NewID("token").String())), Status: model.StatusHeld, ExpiresAt: at.Add(-31 * 24 * time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []int{authCleanupBatchSize, 1, 0} {
		n, _, err := s.CleanupAuthSessionsBatch(context.Background(), at)
		if err != nil || n != want {
			t.Fatalf("deleted %d, want %d: %v", n, want, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := s.CleanupAuthSessionsBatch(ctx, at); err == nil {
		t.Fatal("ignored cancellation")
	}
}
