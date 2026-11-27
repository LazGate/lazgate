package queue

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestMessageLifetime(t *testing.T) {
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	testMessageLifetime(t, s)
}

func testMessageLifetime(t *testing.T, s *SQLStore) {
	ctx := context.Background()
	{
		const table = "transport_outbox_messages"
		enqueue := s.Enqueue
		if err := enqueue(ctx, Message{ID: testID("no-expiry"), ActorID: testID("lifetime")}); err == nil {
			t.Fatal("accepted missing expiry")
		}
		if _, err := s.exec(ctx, `insert into `+table+`(actor_id,id,type,status,available_at_ms,created_at_ms) values(?,?,'x','pending',1,1)`, testID("lifetime"), testID("null-expiry")); err == nil {
			t.Fatal("DB accepted NULL expiry")
		}
		types := []string{"auth_refresh", "runtime_command", "online_snapshot", "traffic_batch", "unknown"}
		statuses := []Status{StatusAcked, StatusApplied, StatusFailed, StatusExpired, StatusSuperseded, StatusPending, StatusInFlight}
		for _, typ := range types {
			for _, status := range statuses {
				id := fmt.Sprintf("%s-%s", typ, status)
				m := Message{ID: testID(id), ActorID: testID("lifetime"), Type: typ, Status: status, ExpirationBase: time.Now(), CreatedAt: time.Now().Add(-30 * 24 * time.Hour), Payload: []byte("preserve input"), ResultPayload: []byte("preserve result")}
				if err := enqueue(ctx, m); err != nil {
					t.Fatal(err)
				}
			}
		}
		if err := s.Cleanup(ctx, DefaultCleanupPolicy()); err != nil {
			t.Fatal(err)
		}
		var count int
		if err := s.queryRow(ctx, "select count(*) from "+table+" where actor_id=?", testID("lifetime")).Scan(&count); err != nil || count != 35 {
			t.Fatalf("newly completed old messages removed: count=%d err=%v", count, err)
		}
		// Generic failed=1 day must not override traffic failed=7 days.
		if _, err := s.exec(ctx, "update "+table+" set terminal_at_ms=? where actor_id=? and status in ('failed','expired')", time.Now().Add(-48*time.Hour).UnixMilli(), testID("lifetime")); err != nil {
			t.Fatal(err)
		}
		if err := s.Cleanup(ctx, DefaultCleanupPolicy()); err != nil {
			t.Fatal(err)
		}
		for _, status := range []Status{StatusFailed, StatusExpired} {
			var input, output string
			if err := s.queryRow(ctx, "select payload,result from "+table+" where actor_id=? and id=?", testID("lifetime"), testID("traffic_batch-"+string(status))).Scan(&input, &output); err != nil {
				t.Fatal(err)
			}
			if input != "preserve input" || output != "preserve result" {
				t.Fatal("payload was redacted")
			}
		}
		if _, err := s.exec(ctx, "update "+table+" set terminal_at_ms=? where actor_id=? and terminal_at_ms is not null", time.Now().Add(-8*24*time.Hour).UnixMilli(), testID("lifetime")); err != nil {
			t.Fatal(err)
		}
		if err := s.Cleanup(ctx, DefaultCleanupPolicy()); err != nil {
			t.Fatal(err)
		}
		if err := s.queryRow(ctx, "select count(*) from "+table+" where actor_id=?", testID("lifetime")).Scan(&count); err != nil || count != 10 {
			t.Fatalf("terminal cleanup left=%d err=%v", count, err)
		}
	}
	m := Message{ID: testID("stable-terminal"), ActorID: testID("lifetime"), Type: "auth_refresh", ExpirationBase: time.Now()}
	if err := s.Enqueue(ctx, m); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkAcked(ctx, m.ID, []byte("ack")); err != nil {
		t.Fatal(err)
	}
	if _, err := s.exec(ctx, "update transport_outbox_messages set terminal_at_ms=123 where id=?", m.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkAcked(ctx, m.ID, []byte("ack")); err != nil {
		t.Fatal(err)
	}
	var terminal int64
	if err := s.queryRow(ctx, "select terminal_at_ms from transport_outbox_messages where id=?", m.ID).Scan(&terminal); err != nil || terminal != 123 {
		t.Fatalf("duplicate completion extends retention: %d %v", terminal, err)
	}
}
