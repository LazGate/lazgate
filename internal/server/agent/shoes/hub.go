package shoes

import (
	"context"

	"errors"
	"google.golang.org/grpc"
	commonpb "laz/generated/nodeproto/agentcommon"
	pb "laz/generated/nodeproto/shoes"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	agentcommon "laz/internal/server/agent/common"
	telemetry "laz/internal/server/agent/common/telemetry"
)

type Store interface {
	telemetry.Store
	agentcommon.InstallationRecordStore
	ListHysteriaSyncConnections(context.Context, util.UUID, agentcommon.Query) ([]agentcommon.StoredConnection[string], error)
}
type Hub struct {
	pb.UnimplementedAgentServer
	*agentcommon.AgentServer[pb.ServerMessage, *pb.AuthManifestResponse]
}

func NewHub(st Store, transport queue.Store) *Hub {
	var source agentcommon.StoredConnectionSourceFunc[string]
	if st != nil {
		source = st.ListHysteriaSyncConnections
	}
	return &Hub{AgentServer: agentcommon.NewAgentServer[pb.ServerMessage, *pb.AuthManifestResponse](
		agentcommon.NewStoredManifestHandler(source, credentialChange, pb.NewManifestResponseBuilder()),
		messages{}, telemetry.NewAdapter[pb.ServerMessage](st, transport, func(util.UUID) bool { return true }), "shoes", agentcommon.NewInstallationLookup(st), transport,
	)}
}
func (h *Hub) Connect(stream grpc.BidiStreamingServer[commonpb.AgentMessage, pb.ServerMessage]) error {
	return h.AgentServer.Connect(stream)
}
func (h *Hub) RequestRuntime(ctx context.Context, node, request util.UUID, kind string, command *commonpb.RuntimeCommand) (*commonpb.AgentMessage, error) {
	return h.Request(ctx, node, request, &pb.ServerMessage{Type: kind, RequestId: protocol.ToProtoUUID(request), RuntimeCommand: command})
}

type messages struct{}

func (messages) BuildServerMessage(p agentcommon.ServerMessageParts[*pb.AuthManifestResponse]) *pb.ServerMessage {
	return &pb.ServerMessage{Type: p.Type, RequestId: protocol.ToProtoUUID(p.RequestID), AuthRefresh: p.AuthRefresh, UsageAck: p.UsageAck, ApplyAgentSettings: p.ApplyAgentSettings, AuthManifestResponse: p.AuthManifestResponse}
}
func (messages) BuildInvalidAuthManifestResponse(id util.UUID, message string) *pb.AuthManifestResponse {
	return &pb.AuthManifestResponse{NodeId: protocol.ToProtoUUID(id), Error: message}
}
func credentialChange(_ context.Context, c agentcommon.StoredConnection[string]) (*pb.CredentialChange, error) {
	change := &pb.CredentialChange{ConnectionId: protocol.ToProtoUUID(c.ConnectionID), Op: commonpb.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE}
	if c.Active {
		change.Op = commonpb.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT
		if c.Material == "" {
			return nil, errors.New("active Shoes connection lacks a password verifier")
		}
		change.Payload = &pb.Credential{PasswordHash: c.Material}
	}
	return change, nil
}
