package queue

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestSQLiteBatchStore(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "batch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	testBatchStore(t, st)
}

func batchMessage(name string) Message {
	return Message{ID: testID(name), ActorID: testID("batch-actor"), Type: "batch-test", Payload: []byte(name), ExpirationBase: time.Now()}
}

func batchRead(t *testing.T, st *SQLStore, msg Message) Message {
	t.Helper()
	v, err := scanMessage(st.queryRow(context.Background(), `select actor_id,id,type,status,available_at_ms,expiration_base_ms,created_at_ms,payload,result,error from transport_outbox_messages where actor_id=? and id=?`, msg.ActorID, msg.ID))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func batchWake(t *testing.T, st *SQLStore, want bool) {
	t.Helper()
	got := false
	select {
	case <-st.OutboxWakeup():
		got = true
	default:
	}
	if got != want {
		t.Fatalf("wakeup = %v, want %v", got, want)
	}
	select {
	case <-st.OutboxWakeup():
		t.Fatal("extra wakeup")
	default:
	}
}

func testBatchStore(t *testing.T, st *SQLStore) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// Discard notifications from any earlier test using this store.
	select {
	case <-st.OutboxWakeup():
	default:
	}
	if err := st.EnqueueBatchIfAbsent(ctx, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkAckedBatch(ctx, nil); err != nil {
		t.Fatal(err)
	}
	batchWake(t, st, false)
	a, b := batchMessage("batch-a"), batchMessage("batch-b")
	for _, invalid := range []Message{{}, {ID: b.ID, ExpirationBase: b.ExpirationBase}, {ActorID: b.ActorID, ExpirationBase: b.ExpirationBase}, {ID: b.ID, ActorID: b.ActorID}} {
		if err := st.EnqueueBatchIfAbsent(ctx, []Message{a, invalid}); err == nil {
			t.Fatal("accepted invalid message")
		}
		var count int
		if err := st.queryRow(ctx, `select count(*) from transport_outbox_messages where actor_id=?`, a.ActorID).Scan(&count); err != nil || count != 0 {
			t.Fatalf("partial validation write: count=%d err=%v", count, err)
		}
		batchWake(t, st, false)
	}
	duplicate := a
	duplicate.Payload = []byte("replacement")
	otherActor := a
	otherActor.ActorID = testID("batch-other-actor")
	if err := st.EnqueueBatchIfAbsent(ctx, []Message{a, duplicate, b, otherActor}); err != nil {
		t.Fatal(err)
	}
	batchWake(t, st, true)
	if got := batchRead(t, st, a); string(got.Payload) != string(a.Payload) || got.Status != StatusPending || got.CreatedAt.IsZero() || got.AvailableAt.IsZero() {
		t.Fatalf("unexpected inserted message: %+v", got)
	}
	if err := st.EnqueueBatchIfAbsent(ctx, []Message{duplicate}); err != nil {
		t.Fatal(err)
	}
	batchWake(t, st, false)
	if err := st.MarkAckedBatch(ctx, []Acknowledgement{{ID: a.ID, Result: []byte("partial")}, {}}); err == nil {
		t.Fatal("accepted zero acknowledgement ID")
	}
	if got := batchRead(t, st, a); got.Status != StatusPending {
		t.Fatal("partial acknowledgement")
	}
	batchWake(t, st, false)
	if err := st.MarkAckedBatch(ctx, []Acknowledgement{{ID: a.ID, Result: []byte("first")}, {ID: b.ID}, {ID: a.ID, Result: []byte("last")}, {ID: testID("missing-batch-id")}}); err != nil {
		t.Fatal(err)
	}
	batchWake(t, st, true)
	for _, msg := range []Message{a, otherActor, b} {
		got := batchRead(t, st, msg)
		want := "last"
		if msg.ID == b.ID {
			want = ""
		}
		if got.Status != StatusAcked || string(got.ResultPayload) != want {
			t.Fatalf("ack result: %+v", got)
		}
	}
	var terminal int64
	if err := st.queryRow(ctx, `select terminal_at_ms from transport_outbox_messages where actor_id=? and id=?`, a.ActorID, a.ID).Scan(&terminal); err != nil || terminal <= 0 {
		t.Fatalf("terminal timestamp=%d err=%v", terminal, err)
	}
	if err := st.MarkAckedBatch(ctx, []Acknowledgement{{ID: a.ID, Result: []byte("again")}}); err != nil {
		t.Fatal(err)
	}
	var repeated int64
	if err := st.queryRow(ctx, `select terminal_at_ms from transport_outbox_messages where actor_id=? and id=?`, a.ActorID, a.ID).Scan(&repeated); err != nil || repeated != terminal {
		t.Fatalf("terminal timestamp changed: %d -> %d err=%v", terminal, repeated, err)
	}
}

func TestSQLiteBatchRollbackOnSQLFailure(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "batch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	a, b := batchMessage("rollback-a"), batchMessage("rollback-b")
	b.Type = "reject"
	if _, err := st.db.Exec(`create trigger reject_insert before insert on transport_outbox_messages when NEW.type='reject' begin select raise(ABORT, 'rejected'); end`); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueBatchIfAbsent(ctx, []Message{a, b}); err == nil {
		t.Fatal("expected SQL failure")
	}
	var count int
	if err := st.queryRow(ctx, `select count(*) from transport_outbox_messages`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("partial SQL write: count=%d err=%v", count, err)
	}
	batchWake(t, st, false)
	if _, err := st.db.Exec(`drop trigger reject_insert`); err != nil {
		t.Fatal(err)
	}
	if err := st.EnqueueBatchIfAbsent(ctx, []Message{a, b}); err != nil {
		t.Fatal(err)
	}
	batchWake(t, st, true)
	if _, err := st.db.Exec(`create trigger reject_update before update on transport_outbox_messages when NEW.type='reject' begin select raise(ABORT, 'rejected'); end`); err != nil {
		t.Fatal(err)
	}
	if err := st.MarkAckedBatch(ctx, []Acknowledgement{{ID: a.ID, Result: []byte("partial")}, {ID: b.ID}}); err == nil {
		t.Fatal("expected SQL failure")
	}
	for _, msg := range []Message{a, b} {
		if got := batchRead(t, st, msg); got.Status != StatusPending || len(got.ResultPayload) != 0 {
			t.Fatalf("partial SQL acknowledgement: %+v", got)
		}
	}
	batchWake(t, st, false)
}
