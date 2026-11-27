package transport

import (
	"context"
	"laz/internal/server/common/storageerrors"
	"laz/internal/server/storage/securequeue"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "github.com/jackc/pgx/v5/stdlib"

	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"

	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/common/events"
	"laz/internal/server/common/model"
)

func TestCompleteStoresEventsAndMarksMessageAtomically(t *testing.T) {
	ctx := context.Background()
	transport, store := newTestStores(t)

	leased := enqueueAndLease(t, ctx, transport, "msg-1")
	if err := store.Complete(ctx, leased, workqueue.Result{
		Status: transportstore.StatusApplied,
		Output: []byte("ok"),
		Events: []model.Event{{
			Topic:       events.AdminTopic(testID("admin")),
			Type:        "test.completed",
			EntityType:  "test",
			EntityID:    testID("entity-1"),
			Message:     "done",
			PayloadJSON: `{"ok":true}`,
		}},
	}); err != nil {
		t.Fatal(err)
	}

	pending, err := collectDeliveredEvents(store, events.AdminTopic(testID("admin")), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 {
		t.Fatalf("expected one pending event, got %#v", pending)
	}
	if pending[0].Type != "test.completed" || pending[0].PayloadJSON != `{"ok":true}` {
		t.Fatalf("unexpected event: %#v", pending[0])
	}

	leasedAgain, err := transport.LeasePending(ctx, transportstore.ServerActorID, 1, time.Millisecond, workqueue.ExpirationPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if len(leasedAgain) != 0 {
		t.Fatalf("expected completed message to be unavailable, got %#v", leasedAgain)
	}
}

func TestPendingCompletionSchedulesRetryWithoutError(t *testing.T) {
	ctx := context.Background()
	transport, st := newTestStores(t)
	msg := enqueueAndLease(t, ctx, transport, "pending-refresh")
	retry := time.Now().Add(time.Minute)
	if err := st.Complete(ctx, msg, workqueue.Result{Status: transportstore.StatusPending, RetryAt: retry, Output: []byte(`{"applied_snapshot_version_ms":42}`)}); err != nil {
		t.Fatal(err)
	}
	var status, reason string
	var available int64
	if err := st.db.QueryRow("select status,error,available_at_ms from transport_outbox_messages where id=?", msg.ID).Scan(&status, &reason, &available); err != nil {
		t.Fatal(err)
	}
	if status != "pending" || reason != "" || available != retry.UnixMilli() {
		t.Fatalf("status=%s reason=%s available=%d", status, reason, available)
	}
	if messages, err := transport.LeasePending(ctx, transportstore.ServerActorID, 1, time.Minute, workqueue.ExpirationPolicy()); err != nil || len(messages) != 0 {
		t.Fatalf("premature retry: %v %v", messages, err)
	}
}

func TestSettingsOperationJournalSurvivesDeliveryAndRetainsLockUntilRestored(t *testing.T) {
	ctx := context.Background()
	raw, err := transportstore.OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	secure, err := securequeue.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	update := workqueue.SettingsUpdate{OperationID: testID("update"), NodeID: testID("node"), Hysteria: &model.Hysteria2NodeConfig{ObfsPassword: "private-password"}}
	first := update.Message(workqueue.SettingsApply)
	op := workqueue.Operation{ID: update.OperationID, NodeID: update.NodeID, Initiator: testID("admin"), Kind: "hysteria2.update"}
	if err := st.StartOperation(ctx, op, "node:node", first); err != nil {
		t.Fatal(err)
	}
	if err := st.StartOperation(ctx, workqueue.Operation{ID: testID("another"), NodeID: testID("node"), Initiator: testID("admin")}, "node:node", first); err != workqueue.ErrOperationBusy {
		t.Fatalf("lock: %v", err)
	}
	var encrypted string
	if err := st.db.QueryRow("select draft from server_operations where id=?", testID("update")).Scan(&encrypted); err != nil || encrypted == "" || strings.Contains(encrypted, "private-password") {
		t.Fatal("draft was not encrypted")
	}
	next := update.Message(workqueue.SettingsRollback)
	if err := st.Complete(ctx, first, workqueue.Result{Status: transportstore.StatusFailed, PublicReason: "port occupied", Next: []transportstore.Message{next}}); err != nil {
		t.Fatal(err)
	}
	if got, err := st.GetOperation(ctx, testID("update")); err != nil || got.State != "restoring" || len(got.Steps) != 1 || got.Steps[0].Reason != "port occupied" {
		t.Fatalf("operation: %+v, %v", got, err)
	}
	if err := st.Complete(ctx, next, workqueue.Result{Status: transportstore.StatusFailed, OperationState: "restore_failed", KeepOperationLock: true}); err != nil {
		t.Fatal(err)
	}
	if err := st.CleanupOperations(ctx, time.Nanosecond); err != nil {
		t.Fatal(err)
	}
	if got, err := st.ActiveOperation(ctx, testID("node")); err != nil || got.State != "restore_failed" {
		t.Fatalf("lock: %+v, %v", got, err)
	}
	if err := st.RetryRollback(ctx, testID("update")); err != nil {
		t.Fatal(err)
	}
	messages, err := secure.LeasePending(ctx, transportstore.ServerActorID, 10, time.Minute, workqueue.ExpirationPolicy())
	if err != nil || len(messages) != 1 || messages[0].ID == next.ID || messages[0].Type != workqueue.SettingsRollback {
		t.Fatalf("retry: %v, %v", len(messages), err)
	}
	if err := st.Complete(ctx, messages[0], workqueue.Result{Status: transportstore.StatusApplied, OperationState: "restored"}); err != nil {
		t.Fatal(err)
	}
	if got, err := st.OperationDraft(ctx, testID("update")); err != nil || got.Hysteria.ObfsPassword != "private-password" {
		t.Fatalf("draft unavailable: %v", err)
	}
	if _, err := st.ActiveOperation(ctx, testID("node")); err != storageerrors.ErrNotFound {
		t.Fatalf("lock not released: %v", err)
	}
	if _, err := st.db.Exec("update server_operations set finished_at_ms=1"); err != nil {
		t.Fatal(err)
	}
	if err := st.CleanupOperations(ctx, time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetOperation(ctx, testID("update")); err != storageerrors.ErrNotFound {
		t.Fatalf("TTL: %v", err)
	}
}

func TestBootstrapIsJournaledBeforeQueueingAndLocksHost(t *testing.T) {
	ctx := context.Background()
	raw, err := transportstore.OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	op := workqueue.Operation{ID: testID("install"), Initiator: testID("admin"), NodeName: "VPN", Kind: "amneziawg.install"}
	if err := st.ReserveBootstrap(ctx, op, "host:192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if err := st.ReserveBootstrap(ctx, workqueue.Operation{ID: testID("other"), NodeID: testID("node"), Initiator: testID("admin")}, "host:192.0.2.1"); err != workqueue.ErrOperationBusy {
		t.Fatalf("host lock: %v", err)
	}
	message := transportstore.Message{ID: testID("first"), Type: "awg.install.prepare", ActorID: transportstore.ServerActorID, ExpirationBase: time.Now()}
	if err := st.FinishBootstrap(ctx, testID("install"), testID("node"), "", &message); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetOperation(ctx, testID("install"))
	if err != nil || got.NodeID != testID("node") || got.CurrentStep != message.Type || len(got.Steps) != 1 || got.Steps[0].Type != "install.bootstrap" {
		t.Fatalf("operation=%+v error=%v", got, err)
	}
	if err := st.Complete(ctx, message, workqueue.Result{Status: transportstore.StatusApplied}); err != nil {
		t.Fatal(err)
	}
	if err := st.ReserveBootstrap(ctx, workqueue.Operation{ID: testID("other"), NodeID: testID("node"), Initiator: testID("admin")}, "host:192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if err := st.FinishBootstrap(ctx, testID("other"), util.UUID{}, "SSH rejected", nil); err != nil {
		t.Fatal(err)
	}
	failed, err := st.GetOperation(ctx, testID("other"))
	if err != nil || failed.State != "failed" || failed.Steps[0].Reason != "SSH rejected" {
		t.Fatalf("operation=%+v error=%v", failed, err)
	}
}

func TestCompleteRollsBackAllChangesWhenEventWriteFails(t *testing.T) {
	ctx := context.Background()
	transport, store := newTestStores(t)
	message := enqueueAndLease(t, ctx, transport, "current")
	if _, err := store.CreateEvent(model.Event{ID: testID("duplicate"), Type: "existing"}); err != nil {
		t.Fatal(err)
	}
	err := store.Complete(ctx, message, workqueue.Result{Next: []transportstore.Message{{ID: testID("next"), ActorID: transportstore.ServerActorID, Type: "step", ExpirationBase: time.Now()}}, Events: []model.Event{{ID: testID("duplicate"), Type: "failed"}}})
	if err == nil {
		t.Fatal("duplicate event accepted")
	}
	var count int
	if err := transport.DB().QueryRow(`select count(*) from transport_outbox_messages where id = ?`, testID("next")).Scan(&count); err != nil || count != 0 {
		t.Fatalf("next message survived rollback: count=%d err=%v", count, err)
	}
	var status string
	if err := transport.DB().QueryRow(`select status from transport_outbox_messages where id = ?`, testID("current")).Scan(&status); err != nil || status != string(transportstore.StatusInFlight) {
		t.Fatalf("current message changed: status=%s err=%v", status, err)
	}
}

func TestCompleteStoresRetryEventsAndRequeuesMessageAtomically(t *testing.T) {
	ctx := context.Background()
	transport, store := newTestStores(t)

	leased := enqueueAndLease(t, ctx, transport, "msg-2")
	retryAt := time.Now().UTC().Add(time.Millisecond)
	if err := store.Complete(ctx, leased, workqueue.Result{
		Status:  transportstore.StatusFailed,
		Output:  []byte("remote failed"),
		RetryAt: retryAt,
		Events: []model.Event{{
			Topic:      events.AdminTopic(testID("admin")),
			Type:       "test.failed",
			EntityType: "test",
			EntityID:   testID("entity-2"),
			Message:    "failed",
		}},
	}); err != nil {
		t.Fatal(err)
	}

	pending, err := collectDeliveredEvents(store, events.AdminTopic(testID("admin")), 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 1 || pending[0].Type != "test.failed" {
		t.Fatalf("expected failure event, got %#v", pending)
	}
	var status string
	var availableAtMS int64
	if err := transport.DB().QueryRow(`select status, available_at_ms from transport_outbox_messages where id = ?`, testID("msg-2")).Scan(&status, &availableAtMS); err != nil {
		t.Fatal(err)
	}
	if status != string(transportstore.StatusPending) || availableAtMS < retryAt.UnixMilli() {
		t.Fatalf("expected pending retryable message, got status=%s available_at_ms=%d", status, availableAtMS)
	}
}

func newTestStores(t *testing.T) (*transportstore.SQLStore, *Store) {
	t.Helper()
	transport, err := transportstore.OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = transport.Close() })
	store, err := New(transport, "")
	if err != nil {
		t.Fatal(err)
	}
	return transport, store
}

func enqueueAndLease(t *testing.T, ctx context.Context, transport *transportstore.SQLStore, id string) transportstore.Message {
	t.Helper()
	if err := transport.Enqueue(ctx, transportstore.Message{
		ID:             testID(id),
		ActorID:        transportstore.ServerActorID,
		Type:           "test_work",
		Status:         transportstore.StatusPending,
		AvailableAt:    time.Now().UTC().Add(-time.Second),
		ExpirationBase: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	leased, err := transport.LeasePending(ctx, transportstore.ServerActorID, 1, time.Minute, workqueue.ExpirationPolicy())
	if err != nil {
		t.Fatal(err)
	}
	if len(leased) != 1 {
		t.Fatalf("expected one leased message, got %#v", leased)
	}
	return leased[0]
}
