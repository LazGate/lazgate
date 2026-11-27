package hysteria

import (
	"context"

	pb "laz/generated/nodeproto/agentcommon"
	vpnproto "laz/generated/nodeproto/hysteria"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

func (h *Hub) RequestRuntime(ctx context.Context, nodeID, requestID util.UUID, kind string, command *pb.RuntimeCommand) (*pb.AgentMessage, error) {
	return h.Request(ctx, nodeID, requestID, &vpnproto.ServerMessage{Type: kind, RequestId: protocol.ToProtoUUID(requestID), RuntimeCommand: command})
}
