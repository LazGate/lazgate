package common

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	commonproto "laz/generated/nodeproto/agentcommon"
	hy "laz/generated/nodeproto/hysteria"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/queue"
	"laz/internal/common/util"
)

type deliveryClient struct {
	processorTestClient
	connected atomic.Bool
	sent      chan util.UUID
}

func (c *deliveryClient) IsConnected() bool { return c.connected.Load() }
func (c *deliveryClient) SendVPNState(_ context.Context, id util.UUID, _ *commonproto.VPNState) (*commonproto.UsageAck, error) {
	c.sent <- id
	return &commonproto.UsageAck{Ok: true}, nil
}
func (c *deliveryClient) SendUsageBatch(_ context.Context, id util.UUID, _ *commonproto.UsageBatch) (*commonproto.UsageAck, error) {
	c.sent <- id
	return &commonproto.UsageAck{Ok: true}, nil
}

type deliveryTransport struct {
	queue.Store
	schedule queue.OutboxSchedule
	silent   bool
	leases   atomic.Int64
}

func (s *deliveryTransport) OutboxWakeup() <-chan struct{} {
	if s.silent {
		return nil
	}
	return s.schedule.OutboxWakeup()
}
func (s *deliveryTransport) NextOutboxWake(ctx context.Context, actor util.UUID, policy queue.ExpirationPolicy) (time.Time, error) {
	return s.schedule.NextOutboxWake(ctx, actor, policy)
}
func (s *deliveryTransport) LeasePending(ctx context.Context, actor util.UUID, n int, lease time.Duration, policy queue.ExpirationPolicy) ([]queue.Message, error) {
	s.leases.Add(1)
	return s.Store.LeasePending(ctx, actor, n, lease, policy)
}

func setupDelivery(t *testing.T, safety time.Duration, silent, connected bool) (*Processor[*hy.EditServerConfig, *hy.ServerMessage], *agentstore.DB, *queue.SQLStore, *deliveryClient, *deliveryTransport) {
	t.Helper()
	st, err := agentstore.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	tr, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	c := &deliveryClient{sent: make(chan util.UUID, 500)}
	c.connected.Store(connected)
	wrapped := &deliveryTransport{Store: tr, schedule: tr, silent: silent}
	p := NewProcessor[*hy.EditServerConfig, *hy.ServerMessage](ProcessorConfig{Identity: Identity{NodeID: util.New()}}, c, nil, st, wrapped)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); p.runDeliveryLoop(ctx, safety) }()
	t.Cleanup(func() { cancel(); <-done; tr.Close(); st.Close() })
	return p, st, tr, c, wrapped
}

func putDelivery(t *testing.T, p *Processor[*hy.EditServerConfig, *hy.ServerMessage], tr *queue.SQLStore, at time.Time) util.UUID {
	t.Helper()
	raw, _ := proto.Marshal(&commonproto.VPNState{FromMs: 1, ToMs: 2, Status: "active"})
	id := util.New()
	if err := tr.Enqueue(context.Background(), queue.Message{ID: id, ActorID: p.cfg.Identity.NodeID, Type: "vpn_state", Payload: raw, AvailableAt: at, ExpirationBase: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return id
}

func awaitDelivery(t *testing.T, c *deliveryClient, id util.UUID) {
	t.Helper()
	select {
	case got := <-c.sent:
		if got != id {
			t.Fatalf("got %v, want %v", got, id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("delivery did not wake")
	}
}

func TestDeliveryWakeAndEarlierDeadline(t *testing.T) {
	p, _, tr, c, _ := setupDelivery(t, time.Hour, false, true)
	putDelivery(t, p, tr, time.Now().Add(time.Hour))
	time.Sleep(30 * time.Millisecond)
	id := putDelivery(t, p, tr, time.Now())
	awaitDelivery(t, c, id)
}

func TestDeliveryDeadlineWithoutWake(t *testing.T) {
	p, _, tr, c, _ := setupDelivery(t, time.Hour, true, true)
	id := putDelivery(t, p, tr, time.Now().Add(80*time.Millisecond))
	requestSignal(p.usageNow)
	awaitDelivery(t, c, id)
}

func TestDeliverySafetyRecoversLostWake(t *testing.T) {
	p, _, tr, c, _ := setupDelivery(t, 40*time.Millisecond, true, true)
	time.Sleep(20 * time.Millisecond)
	id := putDelivery(t, p, tr, time.Now())
	awaitDelivery(t, c, id)
}

func TestDeliveryOfflineDoesNotPollAndReconnectDrains(t *testing.T) {
	p, _, tr, c, wrapped := setupDelivery(t, 20*time.Millisecond, true, false)
	id := putDelivery(t, p, tr, time.Now())
	time.Sleep(80 * time.Millisecond)
	if wrapped.leases.Load() != 0 {
		t.Fatal("offline queue polled")
	}
	c.connected.Store(true)
	requestSignal(p.usageNow)
	awaitDelivery(t, c, id)
}

func TestDeliveryEmptyQueueSleeps(t *testing.T) {
	_, _, _, _, wrapped := setupDelivery(t, time.Hour, false, true)
	deadline := time.Now().Add(time.Second)
	for wrapped.leases.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	time.Sleep(1100 * time.Millisecond)
	if got := wrapped.leases.Load(); got != 1 {
		t.Fatalf("empty queue leased %d times", got)
	}
}

func TestDeliveryRuntimeSourceCommitWakes(t *testing.T) {
	_, st, _, c, _ := setupDelivery(t, time.Hour, false, true)
	time.Sleep(30 * time.Millisecond)
	ctx := context.Background()
	run := util.New()
	now := time.Now().UnixMilli()
	if err := st.ObserveRuntime(ctx, run, "active", now-61000); err != nil {
		t.Fatal(err)
	}
	if err := st.ObserveRuntime(ctx, run, "active", now-30000); err != nil {
		t.Fatal(err)
	}
	if err := st.ObserveRuntime(ctx, run, "active", now); err != nil {
		t.Fatal(err)
	}
	select {
	case <-c.sent:
	case <-time.After(2 * time.Second):
		t.Fatal("runtime source did not wake delivery")
	}
}

func TestDeliveryRecoversLeaseAtDeadline(t *testing.T) {
	p, _, tr, c, _ := setupDelivery(t, time.Hour, true, false)
	id := putDelivery(t, p, tr, time.Now())
	if rows, err := tr.LeasePending(context.Background(), p.cfg.Identity.NodeID, 1, 80*time.Millisecond, queue.ExpirationPolicy{DefaultLifetime: time.Hour}); err != nil || len(rows) != 1 {
		t.Fatalf("lease: %v %v", rows, err)
	}
	c.connected.Store(true)
	requestSignal(p.usageNow)
	awaitDelivery(t, c, id)
}

func TestDeliverySourceRepairDeadline(t *testing.T) {
	p, st, _, c, _ := setupDelivery(t, time.Hour, true, false)
	ctx := context.Background()
	now := time.Now().UnixMilli()
	if err := st.ObserveTraffic(ctx, agentstore.TrafficSnapshot{CollectedMS: now, InvocationID: "11111111111141118111111111111111", Records: []agentstore.UsageRecord{{ConnectionID: util.New(), RXBytes: 1}}}); err != nil {
		t.Fatal(err)
	}
	reports, err := st.ListTelemetryReports(ctx, now, 100)
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports %v %v", reports, err)
	}
	if err := st.DeferTelemetryRepair(ctx, reports[0].ID, time.Now().Add(100*time.Millisecond).UnixMilli()); err != nil {
		t.Fatal(err)
	}
	c.connected.Store(true)
	requestSignal(p.usageNow)
	awaitDelivery(t, c, reports[0].ID)
}

func TestDeliveryDrainsMoreThanOnePass(t *testing.T) {
	p, _, tr, c, _ := setupDelivery(t, time.Hour, true, false)
	want := make(map[util.UUID]bool)
	for i := 0; i < 120; i++ {
		want[putDelivery(t, p, tr, time.Now())] = true
	}
	c.connected.Store(true)
	requestSignal(p.usageNow)
	deadline := time.After(5 * time.Second)
	for len(want) > 0 {
		select {
		case id := <-c.sent:
			if !want[id] {
				t.Fatalf("duplicate or unknown delivery %v", id)
			}
			delete(want, id)
		case <-deadline:
			t.Fatalf("%d messages remained despite ready deadline", len(want))
		}
	}
}
