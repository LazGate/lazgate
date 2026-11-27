package common

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	commonproto "laz/generated/nodeproto/agentcommon"
	hysteriaproto "laz/generated/nodeproto/hysteria"
	agentstore "laz/internal/agent/store"
	protocol "laz/internal/common/protocol"
	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"

	"google.golang.org/grpc"
)

type processorTestClient struct {
	offline    bool
	heartbeats chan *commonproto.Heartbeat
	online     chan *commonproto.OnlineReport
}

func TestOfflineProcessorDoesNotReadOutboxOrSync(t *testing.T) {
	ctx := context.Background()
	st, err := agentstore.Open(filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	client := &processorTestClient{offline: true}
	d := &processorTestDelegate{synced: make(chan struct{}, 1), traffic: agentstore.TrafficSnapshot{CollectedMS: time.Now().UnixMilli(), Records: []agentstore.UsageRecord{{ConnectionID: util.MustParse("63000000-0000-0000-0000-000000000000"), RXBytes: 25}}}}
	tr := &offlineTransport{}
	p := NewProcessor[*hysteriaproto.EditServerConfig, *hysteriaproto.ServerMessage](ProcessorConfig{ReadInvocation: func(context.Context, string) (string, error) { return "11111111111141118111111111111111", nil }}, client, d, st, tr)
	for i := 0; i < 100; i++ {
		p.requestSync(ctx, SyncRequest{Trigger: SyncPeriodic})
		p.flushUsage(ctx)
	}
	if tr.leases != 0 || len(p.syncNow) != 0 {
		t.Fatal("offline queue/sync work")
	}
	p.collectTelemetry(ctx)
	p.sendHeartbeat(ctx)
	reports, err := st.ListTelemetryReports(ctx, time.Now().UnixMilli(), 100)
	if err != nil || len(reports) != 1 {
		t.Fatalf("offline traffic not saved: %v %v", reports, err)
	}
	if len(d.requests) != 0 {
		t.Fatal("offline credential sync")
	}
}

type offlineTransport struct {
	transportstore.NopStore
	leases int
}

func (s *offlineTransport) LeasePending(context.Context, util.UUID, int, time.Duration, transportstore.ExpirationPolicy) ([]transportstore.Message, error) {
	s.leases++
	return nil, nil
}

func TestInvocationChangesDiscardSnapshotAndRetry(t *testing.T) {
	ctx := context.Background()
	st, err := agentstore.Open(filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	d := &processorTestDelegate{traffic: agentstore.TrafficSnapshot{CollectedMS: time.Now().UnixMilli(), Records: []agentstore.UsageRecord{{ConnectionID: util.MustParse("63000000-0000-0000-0000-000000000000"), RXBytes: 25}}}}
	calls := 0
	read := func(context.Context, string) (string, error) {
		calls++
		if calls == 1 {
			return "11111111111141118111111111111111", nil
		}
		return "22222222222242228222222222222222", nil
	}
	p := NewProcessor[*hysteriaproto.EditServerConfig, *hysteriaproto.ServerMessage](ProcessorConfig{ReadInvocation: read}, &processorTestClient{offline: true}, d, st, transportstore.NopStore{})
	if err = p.observeTelemetry(ctx); err != nil {
		t.Fatal(err)
	}
	v, _ := st.GetConnectionTrafficState(ctx, util.MustParse("63000000-0000-0000-0000-000000000000"))
	if v.InvocationID != "22222222222242228222222222222222" || calls != 3 {
		t.Fatalf("%+v calls=%d", v, calls)
	}
	p.cfg.ReadInvocation = func(context.Context, string) (string, error) { return "", errors.New("unavailable") }
	if err = p.observeTelemetry(ctx); err == nil {
		t.Fatal("missing invocation accepted")
	}
	after, _ := st.GetConnectionTrafficState(ctx, util.MustParse("63000000-0000-0000-0000-000000000000"))
	if v != after {
		t.Fatal("baseline advanced on failure")
	}
}

func TestNativeCounterEpochSurvivesOfflineCollection(t *testing.T) {
	ctx := context.Background()
	st, err := agentstore.Open(filepath.Join(t.TempDir(), "agent.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	id := util.MustParse("63000000-0000-0000-0000-000000000000")
	d := &processorTestDelegate{}
	p := NewProcessor[*hysteriaproto.EditServerConfig, *hysteriaproto.ServerMessage](ProcessorConfig{
		CounterIdentityFromTelemetry: true,
		ReadInvocation: func(context.Context, string) (string, error) {
			t.Fatal("native epoch must not read systemd")
			return "", nil
		},
	}, &processorTestClient{offline: true}, d, st, transportstore.NopStore{})
	at := time.Now().Add(-time.Minute).UnixMilli()
	for i, epoch := range []string{"11111111111141118111111111111111", "22222222222242228222222222222222"} {
		d.traffic = agentstore.TrafficSnapshot{InvocationID: epoch, CollectedMS: at + int64(i)*1000, Records: []agentstore.UsageRecord{{ConnectionID: id, RXBytes: int64(100 + i*100)}}}
		if err := p.observeTelemetry(ctx); err != nil {
			t.Fatal(err)
		}
	}
	reports, err := st.ListTelemetryReports(ctx, time.Now().UnixMilli(), 100)
	if err != nil || len(reports) != 2 {
		t.Fatalf("reports=%d err=%v", len(reports), err)
	}
	before, err := st.GetConnectionTrafficState(ctx, id)
	if err != nil || before.ObservedRXBytes != 200 || before.InvocationID != d.traffic.InvocationID {
		t.Fatal(before, err)
	}
	d.traffic.InvocationID = ""
	d.traffic.Records[0].RXBytes = 999
	if err := p.observeTelemetry(ctx); err == nil {
		t.Fatal("missing native epoch accepted")
	}
	after, _ := st.GetConnectionTrafficState(ctx, id)
	if before != after {
		t.Fatal("invalid snapshot changed baseline")
	}
}

func (c *processorTestClient) IsConnected() bool { return !c.offline }
func (c *processorTestClient) SendVPNState(context.Context, util.UUID, *commonproto.VPNState) (*commonproto.UsageAck, error) {
	return &commonproto.UsageAck{Ok: true}, nil
}

func (c *processorTestClient) Run(ctx context.Context, delegate GRPCDelegate[*hysteriaproto.EditServerConfig, *hysteriaproto.ServerMessage]) error {
	delegate.Connected(ctx)
	<-ctx.Done()
	return ctx.Err()
}

func (c *processorTestClient) SendHeartbeat(_ context.Context, heartbeat *commonproto.Heartbeat) error {
	c.heartbeats <- heartbeat
	return nil
}

func (c *processorTestClient) SendOnline(_ context.Context, report *commonproto.OnlineReport) error {
	if c.online != nil {
		c.online <- report
	}
	return nil
}

func (*processorTestClient) SendUsageBatch(context.Context, util.UUID, *commonproto.UsageBatch) (*commonproto.UsageAck, error) {
	return &commonproto.UsageAck{Ok: true}, nil
}

type processorTestDelegate struct {
	mu       sync.Mutex
	requests []SyncRequest
	synced   chan struct{}
	traffic  agentstore.TrafficSnapshot
	online   *commonproto.OnlineReport
}

func (*processorTestDelegate) OpenStream(context.Context, grpc.ClientConnInterface) (Stream[*hysteriaproto.ServerMessage], error) {
	return nil, nil
}

func (d *processorTestDelegate) SyncCredentials(_ context.Context, request SyncRequest) (int64, error) {
	d.mu.Lock()
	d.requests = append(d.requests, request)
	d.mu.Unlock()
	select {
	case d.synced <- struct{}{}:
	default:
	}
	return 123, nil
}

func (d *processorTestDelegate) CollectTelemetry(context.Context) TelemetrySnapshot {
	return TelemetrySnapshot{Traffic: d.traffic, Online: d.online}
}

func (*processorTestDelegate) RuntimeStatus(context.Context) (string, error) {
	return "active", nil
}

func (*processorTestDelegate) ApplyServerConfig(_ context.Context, command *hysteriaproto.EditServerConfig) *commonproto.ServerConfigApplyResult {
	return &commonproto.ServerConfigApplyResult{DesiredRevision: command.GetRevision(), Status: "applied"}
}

func (*processorTestDelegate) ExecuteRuntimeCommand(_ context.Context, command *commonproto.RuntimeCommand) *commonproto.RuntimeCommandResult {
	return &commonproto.RuntimeCommandResult{CommandId: protocol.ToProtoUUID(protocol.UUIDValue(command.GetId())), Status: "ok"}
}

type processorTestState struct {
	snapshots chan agentstore.TrafficSnapshot
}

func (processorTestState) ObserveRuntime(context.Context, util.UUID, string, int64) error {
	return nil
}
func (processorTestState) CleanupTelemetry(context.Context, int64) error                { return nil }
func (processorTestState) DeleteTelemetryReport(context.Context, util.UUID) error       { return nil }
func (processorTestState) DeferTelemetryRepair(context.Context, util.UUID, int64) error { return nil }
func (processorTestState) ListTelemetryReports(context.Context, int64, int) ([]agentstore.TelemetryReport, error) {
	return nil, nil
}

func (s processorTestState) ObserveTraffic(_ context.Context, snapshot agentstore.TrafficSnapshot) error {
	if s.snapshots != nil {
		s.snapshots <- snapshot
	}
	return nil
}

func TestProcessorRunsConnectedSyncAndHeartbeat(t *testing.T) {
	client := &processorTestClient{heartbeats: make(chan *commonproto.Heartbeat, 2)}
	delegate := &processorTestDelegate{synced: make(chan struct{}, 2)}
	processor := NewProcessor[*hysteriaproto.EditServerConfig, *hysteriaproto.ServerMessage](ProcessorConfig{
		Identity:               Identity{NodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000"), AgentType: "hysteria2"},
		AgentVersion:           "test",
		ProtocolVersion:        "test-v1",
		CredentialSyncInterval: time.Hour,
		TelemetryInterval:      time.Hour,
		HeartbeatInterval:      time.Hour,
		ReconnectMinBackoff:    time.Hour,
		ReconnectMaxBackoff:    time.Hour,
	}, client, delegate, processorTestState{}, transportstore.NopStore{})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- processor.Run(ctx) }()

	select {
	case <-delegate.synced:
	case <-time.After(time.Second):
		t.Fatal("connected credential sync was not started")
	}
	select {
	case heartbeat := <-client.heartbeats:
		if protocol.UUIDValue(heartbeat.GetNodeId()) != util.MustParse("6e6f6465-2d31-0000-0000-000000000000") || heartbeat.GetRuntimeStatus() != "active" {
			t.Fatalf("unexpected heartbeat: %+v", heartbeat)
		}
	case <-time.After(time.Second):
		t.Fatal("connected heartbeat was not sent")
	}

	delegate.mu.Lock()
	request := delegate.requests[0]
	delegate.mu.Unlock()
	if request.Trigger != SyncConnected || request.Refresh != nil {
		t.Fatalf("unexpected sync request: %+v", request)
	}

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("processor.Run() error = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("processor did not stop")
	}
}

func TestProcessorPassesAuthRefreshToCredentialSync(t *testing.T) {
	delegate := &processorTestDelegate{synced: make(chan struct{}, 1)}
	processor := NewProcessor[*hysteriaproto.EditServerConfig, *hysteriaproto.ServerMessage](ProcessorConfig{}, &processorTestClient{heartbeats: make(chan *commonproto.Heartbeat, 1)}, delegate, processorTestState{}, transportstore.NopStore{})
	refresh := &commonproto.AuthRefresh{NodeId: protocol.ToProtoUUID(util.MustParse("6e6f6465-2d31-0000-0000-000000000000")), UserId: protocol.ToProtoUUID(util.MustParse("75736572-2d31-0000-0000-000000000000"))}

	if cursor, err := processor.ApplyAuthRefresh(context.Background(), refresh); err != nil || cursor != 123 {
		t.Fatalf("ApplyAuthRefresh() error = %v", err)
	}
	delegate.mu.Lock()
	request := delegate.requests[0]
	delegate.mu.Unlock()
	if request.Trigger != SyncRefresh || request.Refresh != refresh {
		t.Fatalf("unexpected sync request: %+v", request)
	}
}

func TestProcessorStampsIdentityOnTelemetry(t *testing.T) {
	identity := Identity{NodeID: util.MustParse("6e6f6465-2d31-0000-0000-000000000000"), AgentType: "hysteria2"}
	client := &processorTestClient{heartbeats: make(chan *commonproto.Heartbeat, 1), online: make(chan *commonproto.OnlineReport, 1)}
	delegate := &processorTestDelegate{
		synced:  make(chan struct{}, 1),
		traffic: agentstore.TrafficSnapshot{Records: []agentstore.UsageRecord{{ConnectionID: util.MustParse("636f6e6e-6563-7469-6f6e-2d3100000000"), TXBytes: 1}}},
		online:  &commonproto.OnlineReport{NodeId: protocol.ToProtoUUID(util.MustParse("77726f6e-672d-6e6f-6465-000000000000"))},
	}
	state := processorTestState{snapshots: make(chan agentstore.TrafficSnapshot, 1)}
	processor := NewProcessor[*hysteriaproto.EditServerConfig, *hysteriaproto.ServerMessage](
		ProcessorConfig{Identity: identity, ReadInvocation: func(context.Context, string) (string, error) { return "11111111111141118111111111111111", nil }}, client, delegate, state, transportstore.NopStore{},
	)

	processor.collectTelemetry(context.Background())
	if snapshot := <-state.snapshots; len(snapshot.Records) != 1 {
		t.Fatalf("traffic snapshot = %+v", snapshot)
	}

	if report := <-client.online; protocol.UUIDValue(report.GetNodeId()) != identity.NodeID {
		t.Fatalf("online node ID = %q, want %q", protocol.UUIDValue(report.GetNodeId()), identity.NodeID)
	}
}
