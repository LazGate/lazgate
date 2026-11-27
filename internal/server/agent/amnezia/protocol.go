package amnezia

import (
	"context"
	awgconfig "laz/internal/common/protocol/amnezia/config"
	"strings"

	commonproto "laz/generated/nodeproto/agentcommon"
	amneziaproto "laz/generated/nodeproto/amnezia"
	protocol "laz/internal/common/protocol"
	"laz/internal/common/util"
	nativeawg "laz/internal/server/agent/amnezia/config"
	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
)

type amneziaServerMessages struct{}

func (amneziaServerMessages) BuildServerMessage(parts agentprotocol.ServerMessageParts[*amneziaproto.AuthManifestResponse]) *amneziaproto.ServerMessage {
	return &amneziaproto.ServerMessage{
		Type:                 parts.Type,
		RequestId:            protocol.ToProtoUUID(parts.RequestID),
		AuthRefresh:          parts.AuthRefresh,
		UsageAck:             parts.UsageAck,
		ApplyAgentSettings:   parts.ApplyAgentSettings,
		AuthManifestResponse: parts.AuthManifestResponse,
	}
}

func (amneziaServerMessages) BuildInvalidAuthManifestResponse(nodeID util.UUID, message string) *amneziaproto.AuthManifestResponse {
	return &amneziaproto.AuthManifestResponse{NodeId: protocol.ToProtoUUID(nodeID), Error: message}
}

func buildAmneziaCredentialChange(_ context.Context, credential agentprotocol.StoredConnection[model.AmneziaWGSyncMaterial]) (*amneziaproto.CredentialChange, error) {
	material := credential.Material
	if !credential.Active {
		return &amneziaproto.CredentialChange{
			ConnectionId: protocol.ToProtoUUID(material.ConnectionID),
			Op:           commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE,
		}, nil
	}
	desiredStatus := material.DesiredStatus
	if desiredStatus == "" {
		desiredStatus = model.ConnectionStatusActive
	}
	keepalive := material.PersistentKeepalive
	ipv6 := ""
	if material.OutgoingIPv6 {
		address, err := awgconfig.TunnelIPv6(material.NodeID, material.AssignedIPv4)
		if err != nil {
			return nil, err
		}
		ipv6 = address.String()
	}
	if keepalive < 0 {
		keepalive = nativeawg.DefaultPersistentKeepalive
	}
	return &amneziaproto.CredentialChange{
		ConnectionId: protocol.ToProtoUUID(material.ConnectionID),
		Op:           commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT,
		Payload: &amneziaproto.Credential{
			AssignedIpv6:        ipv6,
			PublicKey:           strings.TrimSpace(material.ClientPublicKey),
			PresharedKey:        strings.TrimSpace(material.PresharedKey),
			AssignedIpv4:        strings.TrimSpace(material.AssignedIPv4),
			DesiredStatus:       string(desiredStatus),
			PersistentKeepalive: uint32(keepalive),
		},
	}, nil
}
