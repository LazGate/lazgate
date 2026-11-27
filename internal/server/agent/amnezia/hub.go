package amnezia

import (
	"google.golang.org/grpc"

	commonproto "laz/generated/nodeproto/agentcommon"
	amneziaproto "laz/generated/nodeproto/amnezia"
	transportstore "laz/internal/common/queue"
	agentprotocol "laz/internal/server/agent/common"
	agenttelemetry "laz/internal/server/agent/common/telemetry"
	"laz/internal/server/common/model"
)

type Hub struct {
	amneziaproto.UnimplementedAgentServer
	*agentprotocol.AgentServer[amneziaproto.ServerMessage, *amneziaproto.AuthManifestResponse]
}

func NewHub(st Store, expectedAgentType string, stores ...transportstore.Store) *Hub {
	var manifestSource agentprotocol.StoredConnectionSourceFunc[model.AmneziaWGSyncMaterial]
	if st != nil {
		manifestSource = st.ListAmneziaWGSyncConnections
	}
	transport := agentprotocol.SelectTransportStore(stores)
	telemetry := agenttelemetry.NewAdapter[amneziaproto.ServerMessage](st, transport, nil)
	h := &Hub{}
	h.AgentServer = agentprotocol.NewAgentServer[amneziaproto.ServerMessage, *amneziaproto.AuthManifestResponse](
		agentprotocol.NewStoredManifestHandler(manifestSource, buildAmneziaCredentialChange, amneziaproto.NewManifestResponseBuilder()),
		amneziaServerMessages{},
		telemetry,
		expectedAgentType,
		agentprotocol.NewInstallationLookup(st),
		transport,
	)
	return h
}

func (h *Hub) Connect(stream grpc.BidiStreamingServer[commonproto.AgentMessage, amneziaproto.ServerMessage]) error {
	return h.AgentServer.Connect(stream)
}
