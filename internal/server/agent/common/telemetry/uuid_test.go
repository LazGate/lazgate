package agenttelemetry

import (
	"context"
	"testing"

	commonproto "laz/generated/nodeproto/agentcommon"
	hysteriaproto "laz/generated/nodeproto/hysteria"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
)

func testID(name string) util.UUID {
	return util.MustParse("d860cf58-95ac-4ae6-adfa-cf54778c4bdb").Derive(name)
}

func TestTelemetryRejectsMalformedWireUUIDs(t *testing.T) {
	for name, wire := range map[string]*commonproto.UUID{
		"missing": nil, "empty": {}, "short": {Value: make([]byte, 15)},
		"long": {Value: make([]byte, 17)}, "zero": {Value: make([]byte, 16)},
	} {
		t.Run(name, func(t *testing.T) {
			st := &adapterStore{}
			h := New(st, queue.NopStore{}, nil)
			id := agentprotocol.TelemetryIdentity{NodeID: testID("node"), NodeInstanceID: testID("instance"), InstallationID: testID("installation")}
			if h.HandleHeartbeat(id, &commonproto.Heartbeat{NodeId: wire}, nil) {
				t.Fatal("invalid heartbeat accepted")
			}
			if h.HandleOnline(id, &commonproto.OnlineReport{NodeId: wire}) {
				t.Fatal("invalid online node accepted")
			}
			batch := &commonproto.UsageBatch{NodeId: protocol.ToProtoUUID(id.NodeID), Records: []*commonproto.UsageRecord{{ConnectionId: wire, RxBytes: 1}}}
			if ack, _ := h.HandleUsage(context.Background(), id, testID("request"), batch); ack.GetOk() {
				t.Fatal("invalid usage connection accepted")
			}
			batch.NodeId = wire
			batch.Records[0].ConnectionId = protocol.ToProtoUUID(testID("connection"))
			if ack, _ := h.HandleUsage(context.Background(), id, testID("request"), batch); ack.GetOk() {
				t.Fatal("invalid usage node accepted")
			}
			if ack, _ := h.HandleVPNState(context.Background(), id, testID("request"), &commonproto.VPNState{NodeId: wire}); ack.GetOk() {
				t.Fatal("invalid VPN node accepted")
			}
			adapter := NewAdapter[hysteriaproto.ServerMessage](st, queue.NopStore{}, nil)
			node := agentprotocol.NewStreamNode[*commonproto.AgentMessage, *hysteriaproto.ServerMessage](id.NodeID, id.InstallationID, func() {}, 1, 1)
			if _, ok := adapter.HandleUsageBatch(context.Background(), node, &commonproto.AgentMessage{RequestId: wire, UsageBatch: batch}); ok {
				t.Fatal("invalid request UUID accepted")
			}
			if st.heartbeats != 0 || st.online != 0 || st.applied != 0 || st.vpnStates != 0 {
				t.Fatal("malformed UUID reached storage")
			}
		})
	}
}

func TestUsageDeduplicatesUUIDValuesNotProtoPointers(t *testing.T) {
	connection := testID("connection")
	batch := &commonproto.UsageBatch{NodeId: protocol.ToProtoUUID(testID("node")), Records: []*commonproto.UsageRecord{
		{ConnectionId: protocol.ToProtoUUID(connection), RxBytes: 1},
		{ConnectionId: protocol.ToProtoUUID(connection), RxBytes: 2},
	}}
	if batch.Records[0].ConnectionId == batch.Records[1].ConnectionId {
		t.Fatal("test needs distinct pointers")
	}
	if _, err := decodeUsage(testID("request"), batch, agentprotocol.TelemetryIdentity{NodeID: testID("node")}); err == nil {
		t.Fatal("duplicate UUID value accepted")
	}
}

func TestOnlineConnectionUUIDIsOptionalButMustBeValidWhenPresent(t *testing.T) {
	st := &adapterStore{}
	h := New(st, queue.NopStore{}, nil)
	id := agentprotocol.TelemetryIdentity{NodeID: testID("node"), NodeInstanceID: testID("instance")}
	report := &commonproto.OnlineReport{NodeId: protocol.ToProtoUUID(id.NodeID), Connections: []*commonproto.OnlineConnection{{NativeAuthId: "native/non-UUID", Count: 1}}}
	if !h.HandleOnline(id, report) {
		t.Fatal("native-only connection rejected")
	}
	report.Connections[0].ConnectionId = &commonproto.UUID{Value: []byte("bad")}
	if h.HandleOnline(id, report) || st.online != 1 {
		t.Fatal("malformed present connection UUID accepted")
	}
}
