package common

import (
	"context"
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/util"
)

type AgentSettingsRequester interface {
	RequestAgentSettings(context.Context, util.UUID, util.UUID, *cp.ApplyAgentSettings) (*cp.AgentMessage, error)
}

func (s *AgentServer[Resp, ManifestResp]) RequestAgentSettings(ctx context.Context, nodeID, requestID util.UUID, command *cp.ApplyAgentSettings) (*cp.AgentMessage, error) {
	return s.Request(ctx, nodeID, requestID, s.messages.BuildServerMessage(ServerMessageParts[ManifestResp]{RequestID: requestID, Type: "apply_agent_settings", ApplyAgentSettings: command}))
}
