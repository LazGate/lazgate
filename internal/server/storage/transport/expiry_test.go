package transport

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"laz/internal/common/queue"
	workqueue "laz/internal/server/agent/operations"
)

func TestSettingsExpiryRollsBackAndKeepsLockWhenRollbackExpires(t *testing.T) {
	for _, kind := range []string{"hysteria2.update", "amneziawg.update"} {
		t.Run(kind, func(t *testing.T) {
			raw, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			s, err := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
			if err != nil {
				t.Fatal(err)
			}
			testSettingsExpiry(t, s, kind)
		})
	}
}

func TestPostgresOperationExpiry(t *testing.T) {
	s := postgresOperationStore(t)
	for _, kind := range []string{"hysteria2.update", "amneziawg.update"} {
		testSettingsExpiry(t, s, kind)
	}
}

func postgresOperationStore(t *testing.T) *Store {
	t.Helper()
	base := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("LAZ_TEST_POSTGRES_URL required")
	}
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	schema := fmt.Sprintf("expiry_%d", time.Now().UnixNano())
	if _, err := db.Exec("create schema " + schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Exec("drop schema " + schema + " cascade") })
	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	raw, err := queue.OpenPostgres(u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	s, err := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func testSettingsExpiry(t *testing.T, s *Store, kind string) {
	ctx := context.Background()
	p := workqueue.SettingsUpdate{OperationID: testID("expiry-" + kind), NodeID: testID("n-" + kind), Initiator: testID("admin")}
	first := p.Message(workqueue.SettingsApply)
	first.ExpirationBase = time.Now().Add(-workqueue.SettingsStepLifetime - time.Second)
	if err := s.StartOperation(ctx, workqueue.Operation{ID: p.OperationID, NodeID: p.NodeID, Kind: kind, Initiator: testID("admin")}, "node:"+p.NodeID.String(), first); err != nil {
		t.Fatal(err)
	}
	if err := s.CleanupOperations(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	op, err := s.GetOperation(ctx, p.OperationID)
	if err != nil || op.State != "restoring" || op.CurrentStep != workqueue.SettingsRollback || len(op.Steps) != 1 || op.Steps[0].Reason == "" {
		t.Fatalf("operation=%+v %v", op, err)
	}
	// A late success must neither publish settings nor finish rollback.
	if err := s.Complete(ctx, first, workqueue.Result{Status: queue.StatusApplied, Next: []queue.Message{p.Message(workqueue.SettingsPublish)}}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.queryRow(ctx, s.bind("select count(*) from transport_outbox_messages where id=?"), p.OperationID.Derive(workqueue.SettingsPublish)).Scan(&count); err != nil || count != 0 {
		t.Fatal("late completion advanced workflow")
	}
	if _, err := s.exec(ctx, "update transport_outbox_messages set expiration_base_ms=? where id=?", time.Now().Add(-workqueue.SettingsStepLifetime-time.Second).UnixMilli(), p.OperationID.Derive(workqueue.SettingsRollback)); err != nil {
		t.Fatal(err)
	}
	if err := s.CleanupOperations(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	op, err = s.ActiveOperation(ctx, p.NodeID)
	if err != nil || op.State != "restore_failed" {
		t.Fatalf("rollback lock=%+v %v", op, err)
	}
	if err := s.CleanupOperations(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	if err := s.RetryRollback(ctx, p.OperationID); err != nil {
		t.Fatal(err)
	}
	op, err = s.GetOperation(ctx, p.OperationID)
	if err != nil || op.State != "restoring" {
		t.Fatalf("retry=%+v %v", op, err)
	}
}

func TestRestartExpiryFinishesOperation(t *testing.T) {
	_, s := newTestStores(t)
	ctx := context.Background()
	p := workqueue.RestartPayload{ID: testID("restart-expiry"), NodeID: testID("n"), Deadline: time.Now().Add(-time.Second)}
	if err := s.StartOperation(ctx, workqueue.Operation{ID: p.ID, NodeID: p.NodeID, Initiator: testID("admin"), Kind: "node.restart"}, "node:n", p.Message()); err != nil {
		t.Fatal(err)
	}
	if err := s.CleanupOperations(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	op, err := s.GetOperation(ctx, p.ID)
	if err != nil || op.State != "failed" || len(op.Steps) != 1 || op.Steps[0].Reason == "" {
		t.Fatalf("operation=%+v %v", op, err)
	}
}
