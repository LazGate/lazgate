package agenttelemetry

import (
	"context"
	"testing"

	commonproto "laz/generated/nodeproto/agentcommon"
	amneziaproto "laz/generated/nodeproto/amnezia"
	hysteriaproto "laz/generated/nodeproto/hysteria"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
)

type adapterStore struct {
	usageStore
	heartbeats, online int
}

func (*adapterStore) GetAgentInstallation(id util.UUID) (model.AgentInstallation, error) {
	return model.AgentInstallation{ID: id, NodeInstanceID: testID("instance")}, nil
}
func (*adapterStore) GetNodeInstance(util.UUID) (model.NodeInstance, error) {
	return model.NodeInstance{ID: testID("instance"), NodeID: testID("node")}, nil
}
func (s *adapterStore) UpsertNodeRuntime(model.NodeRuntime) error { s.heartbeats++; return nil }
func (s *adapterStore) UpsertNodeOnlineConnections(util.UUID, []model.NodeOnlineConnection) error {
	s.online++
	return nil
}
func testAdapter[R any](t *testing.T) {
	ctx := context.Background()
	store := &adapterStore{}
	adapter := NewAdapter[R](store, queue.NopStore{}, nil)
	node := agentprotocol.NewStreamNode[*commonproto.AgentMessage, *R](testID("node"), testID("installation"), func() {}, 1, 1)
	adapter.HandleHeartbeat(ctx, node, &commonproto.Heartbeat{NodeId: protocol.ToProtoUUID(testID("node"))})
	adapter.HandleOnline(ctx, node, &commonproto.OnlineReport{NodeId: protocol.ToProtoUUID(testID("node")), AtMs: 1})
	ack, ok := adapter.HandleUsageBatch(ctx, node, &commonproto.AgentMessage{RequestId: protocol.ToProtoUUID(testID("request")), UsageBatch: &commonproto.UsageBatch{NodeId: protocol.ToProtoUUID(testID("node")), Records: []*commonproto.UsageRecord{{ConnectionId: protocol.ToProtoUUID(testID("connection-1")), RxBytes: 1}}}})
	if store.heartbeats != 1 || store.online != 1 || store.applied != 1 || !ok || !ack.GetOk() {
		t.Fatalf("counts %d %d %d ack %v %v", store.heartbeats, store.online, store.applied, ack, ok)
	}
	ack, ok = adapter.HandleUsageBatch(ctx, node, &commonproto.AgentMessage{Type: "vpn_state", RequestId: protocol.ToProtoUUID(testID("state")), VpnState: &commonproto.VPNState{NodeId: protocol.ToProtoUUID(testID("node")), FromMs: 1, ToMs: 2, Status: "active"}})
	if !ok || !ack.GetOk() || store.vpnStates != 1 {
		t.Fatal("VPN history envelope rejected")
	}
	blocked := NewAdapter[R](store, queue.NopStore{}, func(util.UUID) bool { return false })
	blocked.HandleHeartbeat(ctx, node, &commonproto.Heartbeat{NodeId: protocol.ToProtoUUID(testID("node"))})
	blocked.HandleOnline(ctx, node, &commonproto.OnlineReport{NodeId: protocol.ToProtoUUID(testID("node"))})
	if store.heartbeats != 1 || store.online != 1 {
		t.Fatal("node restriction ignored")
	}
	wrong := agentprotocol.NewStreamNode[*commonproto.AgentMessage, *R](testID("other-node"), testID("installation"), func() {}, 1, 1)
	adapter.HandleOnline(ctx, wrong, &commonproto.OnlineReport{NodeId: protocol.ToProtoUUID(testID("other-node"))})
	if store.online != 1 {
		t.Fatal("installation mismatch ignored")
	}
}
func TestHysteriaTelemetryAdapter(t *testing.T) { testAdapter[hysteriaproto.ServerMessage](t) }
func TestAmneziaTelemetryAdapter(t *testing.T)  { testAdapter[amneziaproto.ServerMessage](t) }
