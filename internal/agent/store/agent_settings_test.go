package store

import (
	"context"
	"google.golang.org/protobuf/proto"
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/util"
	"path/filepath"
	"testing"
	"time"
)

func TestRuntimeIntervalTransitionRetainsObservedState(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	policy := &cp.AgentSettings{Revision: 1, Telemetry: &cp.AgentTelemetrySettings{RetentionDays: 14, CollectionIntervalSeconds: 30, HeartbeatIntervalSeconds: 300}}
	if err = s.SaveAgentSettings(ctx, policy); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-300 * time.Second).UnixMilli()
	run := util.New()
	if err = s.ObserveRuntime(ctx, run, "active", at); err != nil {
		t.Fatal(err)
	}
	policy = proto.Clone(policy).(*cp.AgentSettings)
	policy.Revision++
	policy.Telemetry.HeartbeatIntervalSeconds = 5
	if err = s.SaveAgentSettings(ctx, policy); err != nil {
		t.Fatal(err)
	}
	if err = s.ObserveRuntime(ctx, run, "active", at+300000); err != nil {
		t.Fatal(err)
	}
	reports, err := s.ListTelemetryReports(ctx, at+300000, 10)
	if err != nil || len(reports) != 1 {
		t.Fatal(reports, err)
	}
	var report cp.VPNState
	if err = proto.Unmarshal(reports[0].Payload, &report); err != nil || report.Status != "active" || report.FromMs != at || report.ToMs != at+300000 {
		t.Fatal(&report, err)
	}
}

func TestAgentSettingsJSONDefaultsAndInvalidPayload(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	if _, err = s.exec(ctx, `insert into agent_settings(id,payload) values(1,?)`, `{"revision":23,"telemetry":{"retention_days":8,"heartbeat_interval_seconds":60}}`); err != nil {
		t.Fatal(err)
	}
	v, err := s.LoadAgentSettings(ctx)
	if err != nil || v.Revision != 23 || v.Telemetry.RetentionDays != 8 || v.Telemetry.HeartbeatIntervalSeconds != 60 || v.Telemetry.CollectionIntervalSeconds != 30 {
		t.Fatal(v, err)
	}
	for _, raw := range []string{`{"revision":23,"telemetry":{"retention_days":0}}`, `{"revision":"broken"}`, `null`} {
		if _, err = s.exec(ctx, `update agent_settings set payload=? where id=1`, raw); err != nil {
			t.Fatal(err)
		}
		if _, err = s.LoadAgentSettings(ctx); err == nil {
			t.Fatal("corrupt settings accepted", raw)
		}
	}
}

func TestRuntimeUsesAppliedIntervalDuringPartialSettingsFailure(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	run := util.New()
	at := time.Now().Add(-10 * time.Minute).UnixMilli()
	// Desired snapshot committed, but the running processor still checks every 300s.
	v := &cp.AgentSettings{Revision: 2, Telemetry: &cp.AgentTelemetrySettings{RetentionDays: 14, CollectionIntervalSeconds: 30, HeartbeatIntervalSeconds: 5}}
	if err = s.SaveAgentSettings(ctx, v); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err = s.ObserveRuntimeInterval(ctx, run, "active", at+int64(i)*300000, 300*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	reports, err := s.ListTelemetryReports(ctx, at+600000, 10)
	if err != nil || len(reports) != 2 {
		t.Fatal(reports, err)
	}
	for _, r := range reports {
		var v cp.VPNState
		if err = proto.Unmarshal(r.Payload, &v); err != nil || v.Status != "active" {
			t.Fatal("false gap", &v, err)
		}
	}
}
