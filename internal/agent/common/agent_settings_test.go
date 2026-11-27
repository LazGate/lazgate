package common

import (
	"context"
	cp "laz/generated/nodeproto/agentcommon"
	am "laz/generated/nodeproto/amnezia"
	hy "laz/generated/nodeproto/hysteria"
	st "laz/internal/agent/store"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"path/filepath"
	"testing"
	"time"
)

func testSettingsRecovery[C ServerConfigCommand, S ServerMessage[C]](t *testing.T) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	state, err := st.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { state.Close() }()
	outbox, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer outbox.Close()
	identity := Identity{NodeID: util.New()}
	observed := time.Now().Add(-48 * time.Hour).Truncate(time.Millisecond)
	if err = state.ObserveTraffic(ctx, st.TrafficSnapshot{CollectedMS: observed.UnixMilli(), InvocationID: "11111111111141118111111111111111", Records: []st.UsageRecord{{ConnectionID: util.New(), RXBytes: 10}}}); err != nil {
		t.Fatal(err)
	}
	p := NewProcessor[C, S](ProcessorConfig{Identity: identity}, nil, nil, state, outbox)
	if err = p.usage.EnsureOutbox(ctx); err != nil {
		t.Fatal(err)
	}
	policy := &cp.AgentSettings{Revision: 2, Telemetry: &cp.AgentTelemetrySettings{RetentionDays: 3, CollectionIntervalSeconds: 60, HeartbeatIntervalSeconds: 40}}
	if err = p.ApplyAgentSettings(ctx, policy); err != nil {
		t.Fatal(err)
	}
	messages, err := outbox.LeasePending(ctx, identity.NodeID, 10, time.Minute, p.usage.expirationPolicy())
	if err != nil || len(messages) != 1 || !messages[0].Deadline.Equal(observed.Add(72*time.Hour)) {
		t.Fatalf("expiry changed observation time: %+v %v", messages, err)
	}
	// Applying settings no longer writes the transport database.
	p.transport = queue.NopStore{}
	newer := &cp.AgentSettings{Revision: 3, Telemetry: &cp.AgentTelemetrySettings{RetentionDays: 1, CollectionIntervalSeconds: 10, HeartbeatIntervalSeconds: 5}}
	if err = p.ApplyAgentSettings(ctx, newer); err != nil {
		t.Fatal(err)
	}
	state.Close()
	state, err = st.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	p = NewProcessor[C, S](ProcessorConfig{Identity: identity}, nil, nil, state, outbox)
	saved, err := state.LoadAgentSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.ApplyAgentSettings(ctx, saved); err != nil {
		t.Fatal(err)
	}
	if p.heartbeatInterval() != 5*time.Second || p.telemetryInterval() != 10*time.Second {
		t.Fatal("intervals not restored")
	}
	if err = p.ApplyAgentSettings(ctx, policy); err == nil {
		t.Fatal("stale settings accepted")
	}
	if err = outbox.RequeueExpiredLeases(ctx, identity.NodeID, p.usage.expirationPolicy()); err != nil {
		t.Fatal(err)
	}
	messages, err = outbox.LeasePending(ctx, identity.NodeID, 10, time.Minute, p.usage.expirationPolicy())
	if err != nil || len(messages) != 0 {
		t.Fatal("expired backlog delivered", messages, err)
	}
	for i := 0; i < 3; i++ {
		if err = p.usage.EnsureOutbox(ctx); err != nil {
			t.Fatal(err)
		}
	}
	reports, err := state.ListTelemetryReports(ctx, time.Now().UnixMilli(), 100)
	if err != nil || len(reports) != 0 {
		t.Fatal("expired report resurrected", reports, err)
	}
}
func TestTelemetrySettingsBothProtocols(t *testing.T) {
	t.Run("hysteria", testSettingsRecovery[*hy.EditServerConfig, *hy.ServerMessage])
	t.Run("amnezia", testSettingsRecovery[*am.EditServerConfig, *am.ServerMessage])
}

func TestAgentSettingsBootstrapDoesNotReplaceDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	state, err := st.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	outbox, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer outbox.Close()
	bootstrap := &cp.AgentSettings{Revision: 7, Telemetry: &cp.AgentTelemetrySettings{RetentionDays: 7, CollectionIntervalSeconds: 300, HeartbeatIntervalSeconds: 40}}
	cfg := ProcessorConfig{Identity: Identity{NodeID: util.New()}, AgentSettings: bootstrap}
	p := NewProcessor[*hy.EditServerConfig, *hy.ServerMessage](cfg, nil, nil, state, outbox)
	if err = p.initializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	updated := &cp.AgentSettings{Revision: 8, Telemetry: &cp.AgentTelemetrySettings{RetentionDays: 10, CollectionIntervalSeconds: 60, HeartbeatIntervalSeconds: 5}}
	if err = p.ApplyAgentSettings(ctx, updated); err != nil {
		t.Fatal(err)
	}
	state.Close()
	state, err = st.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	p = NewProcessor[*hy.EditServerConfig, *hy.ServerMessage](cfg, nil, nil, state, outbox)
	if err = p.initializeSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if p.telemetryInterval() != time.Minute || p.heartbeatInterval() != 5*time.Second {
		t.Fatal("bootstrap replaced local state")
	}
}

type observedSettingsState struct {
	*st.DB
	traffic chan struct{}
	runtime chan struct{}
}

func (s observedSettingsState) ObserveTraffic(ctx context.Context, v st.TrafficSnapshot) error {
	err := s.DB.ObserveTraffic(ctx, v)
	if err == nil {
		select {
		case s.traffic <- struct{}{}:
		default:
		}
	}
	return err
}
func (s observedSettingsState) ObserveRuntime(ctx context.Context, id util.UUID, status string, at int64) error {
	err := s.DB.ObserveRuntime(ctx, id, status, at)
	if err == nil {
		select {
		case s.runtime <- struct{}{}:
		default:
		}
	}
	return err
}
func TestAgentSettingsOfflineStartupCollectsLocally(t *testing.T) {
	state, err := st.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	tr, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	observed := observedSettingsState{state, make(chan struct{}, 2), make(chan struct{}, 2)}
	initial := &cp.AgentSettings{Revision: 11, Telemetry: &cp.AgentTelemetrySettings{RetentionDays: 7, CollectionIntervalSeconds: 300, HeartbeatIntervalSeconds: 40}}
	cfg := ProcessorConfig{Identity: Identity{NodeID: util.New()}, AgentSettings: initial, ReadInvocation: func(context.Context, string) (string, error) { return "11111111111141118111111111111111", nil }}
	p := NewProcessor[*hy.EditServerConfig, *hy.ServerMessage](cfg, &processorTestClient{offline: true}, &processorTestDelegate{traffic: st.TrafficSnapshot{CollectedMS: time.Now().UnixMilli()}}, observed, tr)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.Run(ctx) }()
	for _, ch := range []chan struct{}{observed.traffic, observed.runtime} {
		select {
		case <-ch:
		case err := <-done:
			t.Fatal(err)
		case <-time.After(2 * time.Second):
			t.Fatal("offline collection did not start")
		}
	}
	if p.telemetryInterval() != 300*time.Second || p.heartbeatInterval() != 40*time.Second {
		t.Fatal("offline bootstrap intervals lost")
	}
	cancel()
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}

func (s observedSettingsState) ObserveRuntimeInterval(ctx context.Context, id util.UUID, status string, at int64, interval time.Duration) error {
	err := s.DB.ObserveRuntimeInterval(ctx, id, status, at, interval)
	if err == nil {
		select {
		case s.runtime <- struct{}{}:
		default:
		}
	}
	return err
}
