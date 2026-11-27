package agenttelemetry

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
)

type usageStore struct {
	vpnStates int
	applied   int
	totalRX   int64
	totalTX   int64
}

func (s *usageStore) ApplyVPNState(model.NodeStatusInterval) error { s.vpnStates++; return nil }

func (s *usageStore) UsageTotalsForConnections(_ util.UUID, records []model.UsageRecord) ([]model.ConnectionUsageTotal, error) {
	for _, r := range records {
		if r.ConnectionID != testID("connection-1") {
			return nil, errors.New("foreign connection")
		}
	}
	return []model.ConnectionUsageTotal{{ConnectionID: testID("connection-1"), RXBytes: s.totalRX, TXBytes: s.totalTX}}, nil
}

func (*usageStore) GetAgentInstallation(util.UUID) (model.AgentInstallation, error) {
	return model.AgentInstallation{}, nil
}
func (*usageStore) GetNodeInstance(util.UUID) (model.NodeInstance, error) {
	return model.NodeInstance{}, nil
}
func (*usageStore) UpsertNodeRuntime(model.NodeRuntime) error { return nil }
func (*usageStore) UpsertNodeOnlineConnections(util.UUID, []model.NodeOnlineConnection) error {
	return nil
}
func (s *usageStore) ApplyUsageRecords(_, _ util.UUID, records []model.UsageRecord) ([]model.ConnectionUsageTotal, bool, error) {
	s.applied++
	for _, record := range records {
		s.totalRX += record.RXBytes
		s.totalTX += record.TXBytes
	}
	return []model.ConnectionUsageTotal{{ConnectionID: testID("connection-1"), RXBytes: s.totalRX, TXBytes: s.totalTX}}, false, nil
}

func TestUsageProcessedLogReplaysOriginalAcknowledgement(t *testing.T) {
	ctx := context.Background()
	transport, err := transportstore.OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer transport.Close()
	store := &usageStore{}
	handler := New(store, transport, nil)
	identity := agentprotocol.TelemetryIdentity{NodeID: testID("node-1"), NodeInstanceID: testID("instance-1")}
	batch := &commonproto.UsageBatch{NodeId: protocol.ToProtoUUID(testID("node-1")), Records: []*commonproto.UsageRecord{{ConnectionId: protocol.ToProtoUUID(testID("connection-1")), RxBytes: 10, TxBytes: 20}}}

	first, ok := handler.HandleUsage(ctx, identity, testID("request-1"), batch)
	if !ok || !first.GetOk() || len(first.GetRecords()) != 1 {
		t.Fatalf("unexpected first ack: %+v ok=%v", first, ok)
	}
	second, ok := handler.HandleUsage(ctx, identity, testID("request-1"), batch)
	if !ok || !second.GetOk() || second.GetRecords()[0].GetRxBytes() != 10 || second.GetRecords()[0].GetTxBytes() != 20 {
		t.Fatalf("unexpected replayed ack: %+v ok=%v", second, ok)
	}
	if store.applied != 1 {
		t.Fatalf("usage side effect executions = %d, want 1", store.applied)
	}
	store.totalRX = 30
	ack, _ := handler.HandleUsage(ctx, identity, testID("request-1"), batch)
	if !ack.GetOk() || ack.GetRecords()[0].GetRxBytes() != 10 {
		t.Fatal("cached ACK must preserve original totals", ack)
	}
	foreign := &commonproto.UsageBatch{NodeId: protocol.ToProtoUUID(testID("node-1")), Records: []*commonproto.UsageRecord{{ConnectionId: protocol.ToProtoUUID(testID("foreign")), RxBytes: 1}}}
	ack, _ = handler.HandleUsage(ctx, identity, testID("request-1"), foreign)
	if ack.GetOk() {
		t.Fatal("processed log bypassed connection validation")
	}
	identity.NodeInstanceID = testID("instance-2")
	ack, _ = handler.HandleUsage(ctx, identity, testID("request-1"), batch)
	if !ack.GetOk() || store.applied != 2 {
		t.Fatal("instances shared processed log receipt", ack, store.applied)
	}
}

func TestVPNStateProcessedLogScopedToInstance(t *testing.T) {
	ctx := context.Background()
	tr, err := transportstore.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	st := &usageStore{}
	h := New(st, tr, nil)
	for _, instance := range []util.UUID{testID("a"), testID("a"), testID("b"), testID("b")} {
		id := agentprotocol.TelemetryIdentity{NodeID: testID("node"), NodeInstanceID: instance, InstallationID: instance}
		ack, _ := h.HandleVPNState(ctx, id, testID("same"), &commonproto.VPNState{NodeId: protocol.ToProtoUUID(testID("node")), FromMs: 1, ToMs: 2, Status: "active"})
		if !ack.GetOk() {
			t.Fatal(ack)
		}
	}
	if st.vpnStates != 2 {
		t.Fatal("VPN processed log not instance-scoped", st.vpnStates)
	}
}
