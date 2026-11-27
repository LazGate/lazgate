package common

import (
	"context"
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"time"
)

func (c *GRPCClient[C, S]) handleAgentSettings(ctx context.Context, delegate GRPCDelegate[C, S], msg S) {
	result := &cp.AgentSettingsResult{Status: "error"}
	envelope, ok := any(msg).(interface{ GetApplyAgentSettings() *cp.ApplyAgentSettings })
	var command *cp.ApplyAgentSettings
	if ok {
		command = envelope.GetApplyAgentSettings()
	}
	switch {
	case command == nil:
		result.Error = "missing agent settings command"
	case protocol.UUIDValue(command.GetInstallationId()) != c.cfg.Identity.InstallationID:
		result.Error = "agent installation does not match"
	case command.ExpiresAtMs <= time.Now().UnixMilli():
		result.Status = "expired"
		result.Error = "agent settings command expired"
	default:
		if applier, ok := delegate.(agentSettingsApplier); ok {
			applyCtx, cancel := context.WithDeadline(ctx, time.UnixMilli(command.ExpiresAtMs))
			err := applier.ApplyAgentSettings(applyCtx, command.Settings)
			cancel()
			if err != nil {
				result.Error = err.Error()
			} else {
				result.Status = "applied"
				result.AppliedRevision = command.Settings.Revision
			}
		} else {
			result.Error = "agent settings handler unavailable"
		}
	}
	reply := &cp.AgentMessage{Type: "agent_settings_result", RequestId: msg.GetRequestId(), AgentSettingsResult: result}
	c.complete(ctx, protocol.UUIDValue(msg.GetRequestId()), "apply_agent_settings", result.Status == "applied", result.Error, result, reply)
}
