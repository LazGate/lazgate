package queue

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func TestSQLiteStoreLeaseRetryAckAndCleanup(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	assertMigrationApplied(t, st, 1)

	now := time.Now().UTC()
	if err := st.Enqueue(ctx, Message{
		ID:             testID("msg-1"),
		ActorID:        testID("node-1"),
		Type:           "auth_refresh",
		Payload:        []byte("payload"),
		Status:         StatusPending,
		AvailableAt:    now.Add(-time.Second),
		ExpirationBase: now.Add(time.Minute).Add(-time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	leased, err := st.LeasePending(ctx, testID("node-1"), 10, time.Millisecond, ExpirationPolicy{DefaultLifetime: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if len(leased) != 1 || leased[0].ID != testID("msg-1") {
		t.Fatalf("unexpected lease: %#v", leased)
	}
	time.Sleep(2 * time.Millisecond)
	if err := st.RequeueExpiredLeases(ctx, testID("node-1"), ExpirationPolicy{DefaultLifetime: time.Hour}); err != nil {
		t.Fatal(err)
	}
	leased, err = st.LeasePending(ctx, testID("node-1"), 10, time.Minute, ExpirationPolicy{DefaultLifetime: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if len(leased) != 1 {
		t.Fatalf("expected re-leased message, got %#v", leased)
	}
	if err := st.MarkAcked(ctx, testID("msg-1"), []byte("ok")); err != nil {
		t.Fatal(err)
	}
	policy := DefaultCleanupPolicy()
	policy.AuthAckedTTL = time.Nanosecond
	if err := st.Cleanup(ctx, policy); err != nil {
		t.Fatal(err)
	}
	leased, err = st.LeasePending(ctx, testID("node-1"), 10, time.Minute, ExpirationPolicy{DefaultLifetime: time.Hour})
	if err != nil {
		t.Fatal(err)
	}
	if len(leased) != 0 {
		t.Fatalf("expected cleaned queue, got %#v", leased)
	}
}

func TestSQLiteStoreProcessedDedup(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	assertMigrationApplied(t, st, 1)

	if claimed, err := st.BeginProcessing(ctx, testID("node-1"), testID("req-1"), "auth_refresh"); err != nil || !claimed {
		t.Fatal(claimed, err)
	}

	if err := st.CompleteProcessing(ctx, testID("node-1"), testID("req-1"), "auth_refresh", StatusSucceeded, []byte("result"), ""); err != nil {
		t.Fatal(err)
	}
	processed, ok, err := st.GetProcessedResult(ctx, testID("node-1"), testID("req-1"))
	if err != nil {
		t.Fatal(err)
	}
	if !ok || processed.Type != "auth_refresh" || string(processed.Result) != "result" {
		t.Fatalf("unexpected processed record: ok=%v record=%#v", ok, processed)
	}
}

func TestSQLiteStoreEnqueueIfAbsentPreservesExistingMessageState(t *testing.T) {
	ctx := context.Background()
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	message := Message{ID: testID("traffic-1"), ActorID: testID("node-1"), Type: "traffic_batch", Payload: []byte("original"), ExpirationBase: time.Now()}
	if err := st.EnqueueIfAbsent(ctx, message); err != nil {
		t.Fatal(err)
	}
	leased, err := st.LeasePending(ctx, testID("node-1"), 1, time.Minute, ExpirationPolicy{DefaultLifetime: time.Hour})
	if err != nil || len(leased) != 1 {
		t.Fatalf("lease: messages=%+v err=%v", leased, err)
	}
	if err := st.EnqueueIfAbsent(ctx, Message{ID: testID("traffic-1"), ActorID: testID("node-1"), Type: "traffic_batch", Payload: []byte("replacement"), ExpirationBase: time.Now()}); err != nil {
		t.Fatal(err)
	}
	var status string
	var input string
	if err := st.db.QueryRow(`select status, payload from transport_outbox_messages where actor_id = ? and id = ?`, testID("node-1"), testID("traffic-1")).Scan(&status, &input); err != nil {
		t.Fatal(err)
	}
	if status != string(StatusInFlight) || input != "original" {
		t.Fatalf("existing message changed: status=%s input=%s", status, input)
	}
}

func assertMigrationApplied(t *testing.T, st *SQLStore, version int64) {
	t.Helper()
	var applied int
	if err := st.db.QueryRow(`select is_applied from `+migrationTable+` where version_id = ?`, version).Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if applied != 1 {
		t.Fatalf("expected migration %d to be applied, got %d", version, applied)
	}
}
