package queue

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestExpirationPolicyChangesWithoutRewritingMessages(t *testing.T) {
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	testExpirationPolicyChanges(t, s)
}

func testExpirationPolicyChanges(t *testing.T, s *SQLStore) {
	ctx := context.Background()
	actor := testID("dynamic-retention")
	base := time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Millisecond)
	policy := func(ttl time.Duration) ExpirationPolicy {
		return ExpirationPolicy{Lifetimes: map[string]time.Duration{"traffic_batch": ttl, "vpn_state": ttl}}
	}
	for _, typ := range []string{"traffic_batch", "vpn_state", "unhandled"} {
		if err := s.Enqueue(ctx, Message{ID: actor.Derive(typ), ActorID: actor, Type: typ, ExpirationBase: base, CreatedAt: base.Add(-time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	// A longer current policy can select existing pending messages without UPDATE.
	if rows, err := s.LeasePending(ctx, actor, 10, time.Minute, policy(24*time.Hour)); err != nil || len(rows) != 0 {
		t.Fatalf("short policy lease: %v %v", rows, err)
	}
	rows, err := s.LeasePending(ctx, actor, 10, time.Minute, policy(72*time.Hour))
	if err != nil || len(rows) != 2 {
		t.Fatalf("long policy lease: %v %v", rows, err)
	}
	for _, m := range rows {
		if !m.ExpirationBase.Equal(base) || !m.Deadline.Equal(base.Add(72*time.Hour)) {
			t.Fatalf("base/deadline: %+v", m)
		}
	}
	// Shrinking the policy also expires in-flight messages, even before lease end.
	if err := s.RequeueExpiredLeases(ctx, actor, policy(24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := s.RequeueExpiredLeases(ctx, actor, policy(7*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if rows, err := s.LeasePending(ctx, actor, 10, time.Minute, policy(7*24*time.Hour)); err != nil || len(rows) != 0 {
		t.Fatalf("resurrected terminal messages: %v %v", rows, err)
	}
	var stored int64
	if err := s.queryRow(ctx, `select expiration_base_ms from transport_outbox_messages where actor_id=? and id=?`, actor, actor.Derive("traffic_batch")).Scan(&stored); err != nil || stored != base.UnixMilli() {
		t.Fatalf("base rewritten: %d %v", stored, err)
	}
	cleanup := DefaultCleanupPolicy()
	cleanup.TelemetryRetention = 24 * time.Hour
	if err := s.Cleanup(ctx, cleanup); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := s.queryRow(ctx, `select count(*) from transport_outbox_messages where actor_id=?`, actor).Scan(&count); err != nil || count != 1 {
		t.Fatalf("hard retention: %d %v", count, err)
	}
	// No handler/policy for this type: it is not leased, expired or scheduled.
	if at, err := s.NextOutboxWake(ctx, actor, policy(24*time.Hour)); err != nil || !at.IsZero() {
		t.Fatalf("unhandled schedule: %v %v", at, err)
	}
}

func TestScheduleUsesCurrentExpirationPolicy(t *testing.T) {
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	actor := testID("schedule-policy")
	base := time.Now().Truncate(time.Millisecond)
	if err := s.Enqueue(ctx, Message{ID: actor, ActorID: actor, Type: "traffic_batch", ExpirationBase: base, AvailableAt: base.Add(10 * 24 * time.Hour)}); err != nil {
		t.Fatal(err)
	}
	for _, ttl := range []time.Duration{time.Hour, 72 * time.Hour} {
		p := ExpirationPolicy{Lifetimes: map[string]time.Duration{"traffic_batch": ttl}}
		at, err := s.NextOutboxWake(ctx, actor, p)
		if err != nil || !at.Equal(base.Add(ttl)) {
			t.Fatalf("wake=%v ttl=%v err=%v", at, ttl, err)
		}
	}
}
