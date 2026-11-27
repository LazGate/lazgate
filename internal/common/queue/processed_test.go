package queue

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"
)

func TestProcessedLog(t *testing.T) {
	s, err := OpenSQLite(t.TempDir() + "/queue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	testProcessedLog(t, s)
}

func testProcessedLog(t *testing.T, s *SQLStore) {
	ctx := context.Background()
	actor, id := testID("log-actor"), testID("log-message")
	if _, ok, err := s.GetProcessedResult(ctx, actor, id); err != nil || ok {
		t.Fatalf("missing result: %v %v", ok, err)
	}
	raw := []byte{0, 255, 42}
	for _, status := range []Status{StatusProcessing, StatusUnprocessed} {
		probe := testID("complete-" + string(status))
		if claimed, err := s.BeginProcessing(ctx, actor, probe, "command"); err != nil || !claimed {
			t.Fatal(claimed, err)
		}
		if status == StatusUnprocessed {
			if err := s.ReleaseProcessing(ctx, actor, probe); err != nil {
				t.Fatal(err)
			}
		}
		typ := "wrong-type"
		if status == StatusUnprocessed {
			typ = "command"
		}
		if err := s.CompleteProcessing(ctx, actor, probe, typ, StatusSucceeded, nil, ""); !errors.Is(err, ErrMessageNotProcessing) {
			t.Fatal("invalid completion accepted", status, err)
		}
	}

	if err := s.CompleteProcessing(ctx, actor, id, "runtime_command", StatusSucceeded, raw, ""); !errors.Is(err, ErrMessageNotProcessing) {
		t.Fatal("completion without claim", err)
	}
	if claimed, err := s.BeginProcessing(ctx, actor, id, "runtime_command"); err != nil || !claimed {
		t.Fatal(claimed, err)
	}
	if err := s.CompleteProcessing(ctx, actor, id, "runtime_command", StatusFailed, raw, "restart failed"); err != nil {
		t.Fatal(err)
	}
	first, ok, err := s.GetProcessedResult(ctx, actor, id)
	if err != nil || !ok || first.Status != StatusFailed || first.Error != "restart failed" || !bytes.Equal(first.Result, raw) || first.ProcessedAt.IsZero() {
		t.Fatalf("result: %+v %v", first, err)
	}
	// Force an old timestamp: even a changed outcome must not extend its retention.
	old := time.Now().Add(-30 * time.Minute).Truncate(time.Millisecond)
	if _, err := s.exec(ctx, `update transport_processed_messages set processed_at_ms=? where actor_id=? and id=?`, old.UnixMilli(), actor, id); err != nil {
		t.Fatal(err)
	}
	if err := s.CompleteProcessing(ctx, actor, id, "runtime_command", StatusSucceeded, []byte("ok"), ""); !errors.Is(err, ErrMessageNotProcessing) {
		t.Fatal(err)
	}
	got, ok, err := s.GetProcessedResult(ctx, actor, id)
	if err != nil || !ok || !got.ProcessedAt.Equal(old) || got.Status != StatusFailed || got.Error != "restart failed" || !bytes.Equal(got.Result, raw) {
		t.Fatalf("repeat: %+v %v", got, err)
	}
	other := testID("other-log-actor")
	if _, ok, err := s.GetProcessedResult(ctx, other, id); err != nil || ok {
		t.Fatalf("actor isolation: %v %v", ok, err)
	}
	if claimed, err := s.BeginProcessing(ctx, other, id, "runtime_command"); err != nil || !claimed {
		t.Fatal(claimed, err)
	}
	if err := s.CompleteProcessing(ctx, other, id, "runtime_command", StatusFailed, []byte("other"), "other error"); err != nil {
		t.Fatal(err)
	}
	for _, status := range []Status{StatusPending, StatusInFlight, StatusApplied, StatusAcked, StatusExpired, StatusSuperseded, "invalid"} {
		if err := s.CompleteProcessing(ctx, actor, id, "runtime_command", status, nil, ""); err == nil {
			t.Fatalf("accepted unfinished status %q", status)
		}
		if _, err := s.exec(ctx, `update transport_processed_messages set status=? where actor_id=? and id=?`, string(status), actor, id); err == nil {
			t.Fatalf("DB accepted unfinished status %q", status)
		}
	}
	// Changing outbox policies must not remove replayable command results.
	policy := DefaultCleanupPolicy()
	policy.RuntimeAckedTTL = time.Nanosecond
	policy.TelemetryRetention = time.Nanosecond
	if err := s.Cleanup(ctx, policy); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.GetProcessedResult(ctx, actor, id); err != nil || !ok {
		t.Fatalf("outbox policy removed result: %v %v", ok, err)
	}
	p := policy.Processed.ByType["runtime_command"]
	p.Failed = 15 * time.Minute
	policy.Processed.ByType["runtime_command"] = p
	if err := s.Cleanup(ctx, policy); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.GetProcessedResult(ctx, actor, id); err != nil || ok {
		t.Fatalf("expired result retained: %v %v", ok, err)
	}
	if _, ok, err := s.GetProcessedResult(ctx, other, id); err != nil || !ok {
		t.Fatalf("fresh failure removed: %v %v", ok, err)
	}
}

func TestProcessedLogRetentionByOutcome(t *testing.T) {
	s, err := OpenSQLite(t.TempDir() + "/queue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	testProcessedRetention(t, s)
}

func testProcessedRetention(t *testing.T, s *SQLStore) {
	ctx := context.Background()
	actor := testID("retention-log")
	tests := []struct {
		name, typ string
		status    Status
		age       time.Duration
		keep      bool
	}{
		{"unprocessed-fresh", "edit_server_config", StatusUnprocessed, time.Hour, true},
		{"unprocessed-expired", "edit_server_config", StatusUnprocessed, 48 * time.Hour, false},
		{"auth-success", "auth_refresh", StatusSucceeded, 20 * time.Minute, false},
		{"auth-failure", "auth_refresh", StatusFailed, 20 * time.Minute, true},
		{"traffic-failure", "traffic_batch", StatusFailed, 48 * time.Hour, true},
		{"ordinary-failure", "edit_server_config", StatusFailed, 48 * time.Hour, false},
		{"traffic-cap", "traffic_batch", StatusSucceeded, 15 * 24 * time.Hour, false},
		{"vpn-cap", "vpn_state", StatusSucceeded, 15 * 24 * time.Hour, false},
		{"vpn-config-result", "server_config_apply_result", StatusSucceeded, 30 * time.Hour, true},
		{"agent-settings-result", "agent_settings_result", StatusFailed, 30 * time.Hour, true},
		{"restart-result", "runtime_command_result", StatusSucceeded, 30 * time.Hour, true},
		{"auth-result", "auth_refresh_result", StatusFailed, 30 * time.Hour, true},
		{"expired-config-result", "server_config_apply_result", StatusSucceeded, 49 * time.Hour, false},
		{"expired-settings-result", "agent_settings_result", StatusFailed, 49 * time.Hour, false},
		{"expired-restart-result", "runtime_command_result", StatusSucceeded, 49 * time.Hour, false},
		{"expired-auth-result", "auth_refresh_result", StatusFailed, 49 * time.Hour, false},
	}
	for _, tt := range tests {
		id := testID(tt.name)
		if claimed, err := s.BeginProcessing(ctx, actor, id, tt.typ); err != nil || !claimed {
			t.Fatal(claimed, err)
		}
		if tt.status == StatusUnprocessed {
			if err := s.ReleaseProcessing(ctx, actor, id); err != nil {
				t.Fatal(err)
			}
		} else if err := s.CompleteProcessing(ctx, actor, id, tt.typ, tt.status, []byte("reply"), "detail"); err != nil {
			t.Fatal(err)
		}

		if _, err := s.exec(ctx, `update transport_processed_messages set processed_at_ms=? where actor_id=? and id=?`, time.Now().Add(-tt.age).UnixMilli(), actor, id); err != nil {
			t.Fatal(err)
		}
	}
	policy := DefaultCleanupPolicy()
	// Extend only successes to exercise the independent hard telemetry cap.
	p := policy.Processed.ByType["traffic_batch"]
	p.Succeeded = 30 * 24 * time.Hour
	policy.Processed.ByType["traffic_batch"] = p
	policy.Processed.ByType["vpn_state"] = p
	if err := s.Cleanup(ctx, policy); err != nil {
		t.Fatal(err)
	}
	for _, tt := range tests {
		got, ok, err := s.GetProcessedResult(ctx, actor, testID(tt.name))
		if err != nil || ok != tt.keep {
			t.Fatalf("%s kept=%v want=%v err=%v", tt.name, ok, tt.keep, err)
		}
		if ok && tt.status != StatusUnprocessed && (string(got.Result) != "reply" || got.Error != "detail") {
			t.Fatal("retained result damaged", got)
		}
	}
}
