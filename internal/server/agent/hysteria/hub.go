package hysteria

import (
	"google.golang.org/grpc"

	commonproto "laz/generated/nodeproto/agentcommon"
	hysteriaproto "laz/generated/nodeproto/hysteria"
	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
	agenttelemetry "laz/internal/server/agent/common/telemetry"
	"laz/internal/server/common/model"
)

type Hub struct {
	hysteriaproto.UnimplementedAgentServer
	*agentprotocol.AgentServer[hysteriaproto.ServerMessage, *hysteriaproto.AuthManifestResponse]
}

func NewHub(st Store, expectedAgentType string, stores ...transportstore.Store) *Hub {
	var manifestSource agentprotocol.StoredConnectionSourceFunc[string]
	if st != nil {
		manifestSource = st.ListHysteriaSyncConnections
	}
	transport := agentprotocol.SelectTransportStore(stores)
	telemetry := agenttelemetry.NewAdapter[hysteriaproto.ServerMessage](st, transport, func(nodeID util.UUID) bool {
		node, err := st.GetNode(nodeID)
		return err != nil || node.Type != model.NodeTypeNativeAmneziaWG
	})
	h := &Hub{}
	h.AgentServer = agentprotocol.NewAgentServer[hysteriaproto.ServerMessage, *hysteriaproto.AuthManifestResponse](
		agentprotocol.NewStoredManifestHandler(manifestSource, buildHysteriaCredentialChange, hysteriaproto.NewManifestResponseBuilder()),
		hysteriaServerMessages{},
		telemetry,
		expectedAgentType,
		agentprotocol.NewInstallationLookup(st),
		transport,
	)
	return h
}

func (h *Hub) Connect(stream grpc.BidiStreamingServer[commonproto.AgentMessage, hysteriaproto.ServerMessage]) error {
	return h.AgentServer.Connect(stream)
}
