package agenttelemetry

import (
	"context"
	"errors"
	"math"
	"time"

	"google.golang.org/protobuf/proto"

	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
)

type Store interface {
	GetAgentInstallation(id util.UUID) (model.AgentInstallation, error)
	GetNodeInstance(id util.UUID) (model.NodeInstance, error)
	UpsertNodeRuntime(model.NodeRuntime) error
	UpsertNodeOnlineConnections(nodeInstanceID util.UUID, connections []model.NodeOnlineConnection) error
	ApplyUsageRecords(requestID util.UUID, nodeInstanceID util.UUID, records []model.UsageRecord) ([]model.ConnectionUsageTotal, bool, error)
	UsageTotalsForConnections(util.UUID, []model.UsageRecord) ([]model.ConnectionUsageTotal, error)
	ApplyVPNState(model.NodeStatusInterval) error
}

type Handler struct {
	store       Store
	transport   transportstore.Store
	nodeAllowed func(util.UUID) bool
}

func New(st Store, transport transportstore.Store, nodeAllowed func(util.UUID) bool) Handler {
	if transport == nil {
		transport = transportstore.NopStore{}
	}
	return Handler{store: st, transport: transport, nodeAllowed: nodeAllowed}
}

func Identity(st Store, nodeID util.UUID, installationID util.UUID) (agentprotocol.TelemetryIdentity, bool) {
	if st == nil || nodeID.IsZero() || installationID.IsZero() {
		return agentprotocol.TelemetryIdentity{}, false
	}
	installation, err := st.GetAgentInstallation(installationID)
	if err != nil || installation.ID != installationID || installation.NodeInstanceID.IsZero() {
		return agentprotocol.TelemetryIdentity{}, false
	}
	instance, err := st.GetNodeInstance(installation.NodeInstanceID)
	if err != nil || instance.NodeID != nodeID || instance.ID != installation.NodeInstanceID {
		return agentprotocol.TelemetryIdentity{}, false
	}
	return agentprotocol.TelemetryIdentity{NodeID: nodeID, InstallationID: installation.ID, NodeInstanceID: instance.ID}, true
}

func (h Handler) HandleHeartbeat(id agentprotocol.TelemetryIdentity, heartbeat *commonproto.Heartbeat, after func()) bool {
	nodeID, err := protocol.FromProtoUUID(heartbeat.GetNodeId())
	if err != nil || nodeID != id.NodeID || !h.allowed(id.NodeID) || h.store == nil {
		return false
	}
	runtime := model.NodeRuntime{
		AgentInstallationID:       id.InstallationID,
		NodeInstanceID:            id.NodeInstanceID,
		AgentStatus:               "online",
		HeartbeatIntervalSeconds:  int(heartbeat.GetHeartbeatIntervalSeconds()),
		CollectionIntervalSeconds: int(heartbeat.GetCollectionIntervalSeconds()),
		LastHeartbeatAt:           time.Now().UTC(),
		AgentVersion:              heartbeat.GetAgentVersion(),
		ProtocolVersion:           heartbeat.GetProtocolVersion(),
		ServiceStatus:             heartbeat.GetRuntimeStatus(),
	}
	if cert := heartbeat.GetCertificate(); cert != nil {
		runtime.CertificateExpiresAt = cert.ExpiresAtUnix
		runtime.CertificateCollectionFailed = cert.CollectionFailed
	}
	_ = h.store.UpsertNodeRuntime(runtime)
	if after != nil {
		after()
	}
	return true
}

func (h Handler) HandleOnline(id agentprotocol.TelemetryIdentity, report *commonproto.OnlineReport) bool {
	nodeID, err := protocol.FromProtoUUID(report.GetNodeId())
	if err != nil || nodeID != id.NodeID || !h.allowed(id.NodeID) || h.store == nil {
		return false
	}
	connections := make([]model.NodeOnlineConnection, 0, len(report.GetConnections()))
	for _, item := range report.GetConnections() {
		connectionID, err := protocol.OptionalFromProtoUUID(item.GetConnectionId())
		if item == nil || err != nil {
			return false
		}
		connections = append(connections, model.NodeOnlineConnection{NodeInstanceID: id.NodeInstanceID, ConnectionID: connectionID, NativeAuthID: item.GetNativeAuthId(), Count: int(item.GetCount()), LastSeenAt: util.FromUnixMilli(report.GetAtMs())})
	}
	return h.store.UpsertNodeOnlineConnections(id.NodeInstanceID, connections) == nil
}

func (h Handler) HandleUsage(ctx context.Context, id agentprotocol.TelemetryIdentity, requestID util.UUID, batch *commonproto.UsageBatch) (*commonproto.UsageAck, bool) {
	if requestID.IsZero() || !h.allowed(id.NodeID) || h.store == nil {
		return nil, false
	}
	processed, claimed, err := transportstore.AcquireProcessing(ctx, h.transport, id.NodeInstanceID, requestID, "traffic_batch")
	if err != nil {
		return &commonproto.UsageAck{Ok: false}, true
	}
	if claimed {
		defer transportstore.ReleaseIncomplete(h.transport, id.NodeInstanceID, requestID)
	}
	records, err := decodeUsage(requestID, batch, id)
	if err != nil {
		if claimed {
			if saveErr := h.transport.CompleteProcessing(ctx, id.NodeInstanceID, requestID, "traffic_batch", transportstore.StatusFailed, nil, err.Error()); saveErr != nil {
				return nil, false
			}
		}
		return &commonproto.UsageAck{Ok: false}, true
	}
	if !claimed {
		// Recheck ownership before disclosing a saved acknowledgement.
		if _, err := h.store.UsageTotalsForConnections(id.NodeInstanceID, records); err != nil {
			return &commonproto.UsageAck{Ok: false}, true
		}
		ack := &commonproto.UsageAck{}
		if proto.Unmarshal(processed.Result, ack) != nil {
			return &commonproto.UsageAck{Ok: false}, true
		}
		return ack, true
	}
	totals, _, err := h.store.ApplyUsageRecords(requestID, id.NodeInstanceID, records)
	if err != nil {
		return &commonproto.UsageAck{Ok: false}, true
	}
	ack := &commonproto.UsageAck{Ok: true, Records: make([]*commonproto.AcknowledgedUsage, 0, len(totals))}
	for _, total := range totals {
		ack.Records = append(ack.Records, &commonproto.AcknowledgedUsage{ConnectionId: protocol.ToProtoUUID(total.ConnectionID), RxBytes: total.RXBytes, TxBytes: total.TXBytes})
	}
	raw, err := proto.Marshal(ack)
	if err != nil {
		return &commonproto.UsageAck{Ok: false}, true
	}
	if err := h.transport.CompleteProcessing(ctx, id.NodeInstanceID, requestID, "traffic_batch", transportstore.StatusSucceeded, raw, ""); err != nil {
		return &commonproto.UsageAck{Ok: false}, true
	}

	return ack, true
}

func decodeUsage(requestID util.UUID, batch *commonproto.UsageBatch, id agentprotocol.TelemetryIdentity) ([]model.UsageRecord, error) {
	if batch == nil {
		return nil, errors.New("empty usage report")
	}
	nodeID, err := protocol.FromProtoUUID(batch.GetNodeId())
	if err != nil || nodeID != id.NodeID {
		return nil, errors.New("usage report node mismatch")
	}
	records := make([]model.UsageRecord, 0, len(batch.GetRecords()))
	seen := make(map[util.UUID]struct{}, len(batch.GetRecords()))
	for _, record := range batch.GetRecords() {
		connectionID, err := protocol.FromProtoUUID(record.GetConnectionId())
		if err != nil || record.GetTxBytes() < 0 || record.GetRxBytes() < 0 {
			return nil, errors.New("invalid usage record")
		}
		if record.GetTxBytes() > math.MaxInt64-record.GetRxBytes() {
			return nil, errors.New("usage values overflow")
		}
		if _, duplicate := seen[connectionID]; duplicate {
			return nil, errors.New("duplicate connection in usage report")
		}
		seen[connectionID] = struct{}{}
		records = append(records, model.UsageRecord{RequestID: requestID, NodeInstanceID: id.NodeInstanceID, FromMS: batch.GetFromMs(), ToMS: batch.GetToMs(), ConnectionID: connectionID, TXBytes: record.GetTxBytes(), RXBytes: record.GetRxBytes()})
	}
	if len(records) == 0 {
		return nil, errors.New("usage report has no records")
	}
	return records, nil
}

func (h Handler) allowed(nodeID util.UUID) bool {
	return !nodeID.IsZero() && (h.nodeAllowed == nil || h.nodeAllowed(nodeID))
}

func (h Handler) HandleVPNState(ctx context.Context, id agentprotocol.TelemetryIdentity, requestID util.UUID, v *commonproto.VPNState) (*commonproto.UsageAck, bool) {
	nodeID, err := protocol.FromProtoUUID(v.GetNodeId())
	if err != nil || nodeID != id.NodeID || requestID.IsZero() || !h.allowed(id.NodeID) || h.store == nil {
		return &commonproto.UsageAck{}, true
	}
	processed, claimed, err := transportstore.AcquireProcessing(ctx, h.transport, id.NodeInstanceID, requestID, "vpn_state")
	if err != nil {
		return &commonproto.UsageAck{}, true
	}
	if !claimed {
		ack := &commonproto.UsageAck{}
		if proto.Unmarshal(processed.Result, ack) != nil {
			return &commonproto.UsageAck{}, true
		}
		return ack, true
	}
	defer transportstore.ReleaseIncomplete(h.transport, id.NodeInstanceID, requestID)

	err = h.store.ApplyVPNState(model.NodeStatusInterval{ID: requestID, AgentInstallationID: id.InstallationID, NodeInstanceID: id.NodeInstanceID, Status: v.GetStatus(), StartedAtMS: v.GetFromMs(), EndedAtMS: v.GetToMs()})
	if err != nil {
		return &commonproto.UsageAck{}, true
	}
	ack := &commonproto.UsageAck{Ok: true}
	raw, err := proto.Marshal(ack)
	if err == nil {
		err = h.transport.CompleteProcessing(ctx, id.NodeInstanceID, requestID, "vpn_state", transportstore.StatusSucceeded, raw, "")
	}
	if err != nil {
		return &commonproto.UsageAck{}, true
	}
	return ack, true
}
