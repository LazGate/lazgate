package agenttelemetry

import (
	"context"

	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
)

type Adapter[R any] struct {
	handler Handler
	store   Store
}

func NewAdapter[R any](store Store, transport queue.Store, allowed func(util.UUID) bool) Adapter[R] {
	return Adapter[R]{handler: New(store, transport, allowed), store: store}
}
func (a Adapter[R]) HandleHeartbeat(_ context.Context, node *agentprotocol.StreamNode[*commonproto.AgentMessage, *R], report *commonproto.Heartbeat) {
	if id, ok := Identity(a.store, node.NodeID(), node.InstallationID()); ok {
		a.handler.HandleHeartbeat(id, report, nil)
	}
}
func (a Adapter[R]) HandleOnline(_ context.Context, node *agentprotocol.StreamNode[*commonproto.AgentMessage, *R], report *commonproto.OnlineReport) {
	if id, ok := Identity(a.store, node.NodeID(), node.InstallationID()); ok {
		a.handler.HandleOnline(id, report)
	}
}
func (a Adapter[R]) HandleUsageBatch(ctx context.Context, node *agentprotocol.StreamNode[*commonproto.AgentMessage, *R], msg *commonproto.AgentMessage) (*commonproto.UsageAck, bool) {
	id, ok := Identity(a.store, node.NodeID(), node.InstallationID())
	if !ok {
		return nil, false
	}
	requestID, err := protocol.FromProtoUUID(msg.GetRequestId())
	if err != nil {
		return nil, false
	}
	if msg.GetType() == "vpn_state" {
		return a.handler.HandleVPNState(ctx, id, requestID, msg.GetVpnState())
	}
	return a.handler.HandleUsage(ctx, id, requestID, msg.GetUsageBatch())
}
