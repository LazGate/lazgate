package hysteria

import (
	"context"
	"errors"

	commonproto "laz/generated/nodeproto/agentcommon"
	hysteriaproto "laz/generated/nodeproto/hysteria"
	protocol "laz/internal/common/protocol"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
)

type hysteriaServerMessages struct{}

func (hysteriaServerMessages) BuildServerMessage(parts agentprotocol.ServerMessageParts[*hysteriaproto.AuthManifestResponse]) *hysteriaproto.ServerMessage {
	return &hysteriaproto.ServerMessage{
		Type:                 parts.Type,
		RequestId:            protocol.ToProtoUUID(parts.RequestID),
		AuthRefresh:          parts.AuthRefresh,
		UsageAck:             parts.UsageAck,
		ApplyAgentSettings:   parts.ApplyAgentSettings,
		AuthManifestResponse: parts.AuthManifestResponse,
	}
}

func (hysteriaServerMessages) BuildInvalidAuthManifestResponse(nodeID util.UUID, message string) *hysteriaproto.AuthManifestResponse {
	return &hysteriaproto.AuthManifestResponse{NodeId: protocol.ToProtoUUID(nodeID), Error: message}
}

func buildHysteriaCredentialChange(_ context.Context, credential agentprotocol.StoredConnection[string]) (*hysteriaproto.CredentialChange, error) {
	change := &hysteriaproto.CredentialChange{
		ConnectionId: protocol.ToProtoUUID(credential.ConnectionID),
		Op:           commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE,
	}
	if !credential.Active {
		return change, nil
	}
	passwordHash := credential.Material
	if passwordHash == "" {
		return nil, errors.New("active Hysteria credential has no password hash")
	}
	change.Op = commonproto.CredentialChangeOp_CREDENTIAL_CHANGE_OP_UPSERT
	change.Payload = &hysteriaproto.Credential{PasswordHash: passwordHash, NativeAuthId: credential.ConnectionID.String()}
	return change, nil
}
