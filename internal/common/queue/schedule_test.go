package queue

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"laz/internal/common/util"
)

func TestSQLiteOutboxSchedule(t *testing.T) {
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	testOutboxSchedule(t, s)
}

func TestPostgresOutboxSchedule(t *testing.T) {
	base := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("set LAZ_TEST_POSTGRES_URL")
	}
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := fmt.Sprintf("queue_schedule_%d", time.Now().UnixNano())
	if _, err := db.Exec(`create schema ` + schema); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(`drop schema ` + schema + ` cascade`)
	s, err := OpenPostgres(postgresURLWithSearchPath(t, base, schema))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	testOutboxSchedule(t, s)
	testPreparedSQLReuseAndCloseRace(t, s)
}

func testOutboxSchedule(t *testing.T, s *SQLStore) {
	t.Helper()
	ctx := context.Background()
	actor := testID("schedule-actor")
	now := time.Now().UTC().Truncate(time.Millisecond)
	wake := s.OutboxWakeup()
	checkWake := func(want bool) {
		t.Helper()
		select {
		case <-wake:
			if !want {
				t.Fatal("unexpected wake")
			}
		default:
			if want {
				t.Fatal("missing wake")
			}
		}
	}
	checkDeadline := func(want time.Time) {
		t.Helper()
		got, err := s.NextOutboxWake(ctx, actor, ExpirationPolicy{DefaultLifetime: time.Hour})
		if err != nil || !got.Equal(want) {
			t.Fatalf("deadline=%v want=%v err=%v", got, want, err)
		}
	}
	checkDeadline(time.Time{})
	if _, err := s.NextOutboxWake(ctx, util.UUID{}, ExpirationPolicy{DefaultLifetime: time.Hour}); err == nil {
		t.Fatal("expected zero actor rejection")
	}
	m := Message{ID: testID("schedule-message"), ActorID: actor, Type: "test", AvailableAt: now.Add(time.Hour), ExpirationBase: now.Add(time.Hour)}
	if err := s.Enqueue(ctx, m); err != nil {
		t.Fatal(err)
	}
	checkWake(true)
	// A wake always observes the committed row, not an uncommitted insertion.
	checkDeadline(m.AvailableAt)
	if err := s.EnqueueIfAbsent(ctx, m); err != nil {
		t.Fatal(err)
	}
	checkWake(false)
	bad := m
	bad.ExpirationBase = time.Time{}
	if err := s.Enqueue(ctx, bad); err == nil {
		t.Fatal("expected validation error")
	}
	checkWake(false)
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if err := s.Enqueue(cancelled, m); err == nil {
		t.Fatal("expected cancelled enqueue error")
	}
	checkWake(false)
	if claimed, err := s.BeginProcessing(ctx, actor, m.ID, m.Type); err != nil || !claimed {
		t.Fatal(claimed, err)
	}
	if err := s.CompleteProcessing(ctx, actor, m.ID, m.Type, StatusSucceeded, nil, ""); err != nil {
		t.Fatal(err)
	}
	checkWake(false)
	other := m
	other.ID = testID("other")
	other.ActorID = testID("other-actor")
	other.AvailableAt = now
	if err := s.Enqueue(ctx, other); err != nil {
		t.Fatal(err)
	}
	checkWake(true)
	checkDeadline(m.AvailableAt)
	m.ExpirationBase = now.Add(-30 * time.Minute)
	if err := s.Enqueue(ctx, m); err != nil {
		t.Fatal(err)
	}
	checkWake(true)
	checkDeadline(m.ExpirationBase.Add(time.Hour))
	m.AvailableAt = now.Add(-time.Minute)
	if err := s.Enqueue(ctx, m); err != nil {
		t.Fatal(err)
	}
	checkWake(true)
	leased, err := s.LeasePending(ctx, actor, 10, time.Hour, ExpirationPolicy{DefaultLifetime: time.Hour})
	if err != nil || len(leased) != 1 {
		t.Fatalf("lease=%v err=%v", leased, err)
	}
	checkWake(false)
	checkDeadline(m.ExpirationBase.Add(time.Hour)) // TTL precedes the in-flight lease.
	if err := s.MarkFailed(ctx, m.ID, "retry", now.Add(5*time.Minute)); err != nil {
		t.Fatal(err)
	}
	checkWake(true)
	checkDeadline(now.Add(5 * time.Minute))
	if err := s.MarkFailed(ctx, m.ID, "retry now", now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	checkWake(true)
	if _, err := s.LeasePending(ctx, actor, 1, time.Minute, ExpirationPolicy{DefaultLifetime: time.Hour}); err != nil {
		t.Fatal(err)
	}
	checkWake(false)
	var leaseMS int64
	if err := s.queryRow(ctx, `select available_at_ms from transport_outbox_messages where actor_id=? and id=?`, actor, m.ID).Scan(&leaseMS); err != nil {
		t.Fatal(err)
	}
	checkDeadline(time.UnixMilli(leaseMS))
	if err := s.RequeueExpiredLeases(ctx, actor, ExpirationPolicy{DefaultLifetime: time.Hour}); err != nil {
		t.Fatal(err)
	}
	checkWake(false)
	if _, err := s.exec(ctx, `update transport_outbox_messages set available_at_ms=? where actor_id=?`, now.Add(-time.Minute).UnixMilli(), actor); err != nil {
		t.Fatal(err)
	}
	if err := s.RequeueExpiredLeases(ctx, actor, ExpirationPolicy{DefaultLifetime: time.Hour}); err != nil {
		t.Fatal(err)
	}
	checkWake(true)
	if err := s.RequeueExpiredLeases(ctx, actor, ExpirationPolicy{DefaultLifetime: time.Hour}); err != nil {
		t.Fatal(err)
	}
	checkWake(false)
	if err := s.MarkAcked(ctx, m.ID, nil); err != nil {
		t.Fatal(err)
	}
	checkDeadline(time.Time{})
	if err := s.MarkFailed(ctx, m.ID, "ignored retry", now); err != nil {
		t.Fatal(err)
	}
	checkWake(false)
}

func TestPreparedSQLReuseAndCloseRace(t *testing.T) {
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	testPreparedSQLReuseAndCloseRace(t, s)
}

func testPreparedSQLReuseAndCloseRace(t *testing.T, s *SQLStore) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	first, err := s.statement(ctx, "select 1")
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.statement(ctx, "select 1")
	if err != nil || first != again {
		t.Fatalf("statement not reused: %v", err)
	}
	var wg sync.WaitGroup
	started := make(chan struct{}, 16)
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.LeasePending(ctx, testID("race"), 1, time.Minute, ExpirationPolicy{DefaultLifetime: time.Hour})
			if err != nil {
				t.Errorf("initial lease: %v", err)
			}
			started <- struct{}{}
			for j := 0; j < 30; j++ {
				s.NotifyOutbox()
				_, _ = s.NextOutboxWake(ctx, testID("race"), ExpirationPolicy{DefaultLifetime: time.Hour})
				_, _ = s.LeasePending(ctx, testID("race"), 1, time.Minute, ExpirationPolicy{DefaultLifetime: time.Hour})
			}
		}()
	}
	for i := 0; i < 16; i++ {
		<-started
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	wg.Wait()
	if _, err := s.statement(ctx, "select 1"); err == nil {
		t.Fatal("prepare after close succeeded")
	}
	if _, err := first.QueryContext(ctx, "a", "a", "a", "a"); err == nil {
		t.Fatal("cached statement remained open")
	}
}

func TestOutboxScheduleIndexProbes(t *testing.T) {
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	actor := testID("plan")
	rows, err := s.db.Query(`explain query plan `+outboxScheduleSQL("type=?"), SQLArgs(s.dialect, []any{actor, "test", time.Hour.Milliseconds(), actor, "test", actor, "test", time.Hour.Milliseconds(), actor, "test"})...)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	probes := 0
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(detail, "SEARCH transport_outbox_messages USING COVERING INDEX") {
			probes++
		}
		if strings.Contains(detail, "SCAN transport_outbox_messages") || strings.Contains(detail, "TEMP B-TREE") {
			t.Fatalf("unindexed schedule: %s", detail)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if probes != 4 {
		t.Fatalf("indexed probes=%d want=4", probes)
	}
}

func TestOutboxIDUpdateUsesIndex(t *testing.T) {
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	rows, err := s.db.Query(`explain query plan update transport_outbox_messages set status=? where id=?`, "acked", testID("ack-index"))
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	found := false
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(detail, "SCAN transport_outbox_messages") {
			t.Fatalf("unindexed update: %s", detail)
		}
		found = found || strings.Contains(detail, "USING INDEX idx_transport_outbox_id")
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !found {
		t.Fatal("outbox update did not use ID index")
	}
}

func TestOutboxWakeOnlyAfterSQLSuccess(t *testing.T) {
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	wake := s.OutboxWakeup()
	m := Message{ID: testID("commit-message"), ActorID: testID("commit-actor"), Type: "test", ExpirationBase: time.Now()}
	// Occupy the only connection so enqueue cannot commit yet.
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	done := make(chan error, 1)
	go func() { done <- s.Enqueue(ctx, m) }()
	deadline := time.Now().Add(time.Second)
	for s.db.Stats().WaitCount == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if s.db.Stats().WaitCount == 0 {
		t.Fatal("enqueue did not wait for connection")
	}
	select {
	case <-wake:
		t.Fatal("wake before commit")
	default:
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	select {
	case <-wake:
	default:
		t.Fatal("missing committed wake")
	}
	var count int
	if err := s.queryRow(ctx, `select count(*) from transport_outbox_messages`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("count=%d err=%v", count, err)
	}
	if _, err := s.db.Exec(`create trigger reject_queue_insert before insert on transport_outbox_messages begin select raise(abort, 'rejected'); end`); err != nil {
		t.Fatal(err)
	}
	m.ID = testID("rejected-message")
	if err := s.Enqueue(ctx, m); err == nil {
		t.Fatal("expected SQL failure")
	}
	if err := s.EnqueueIfAbsent(ctx, m); err == nil {
		t.Fatal("expected SQL failure")
	}
	select {
	case <-wake:
		t.Fatal("wake after failed insert")
	default:
	}
}
