package common

import (
	"context"
	"errors"
	"log/slog"

	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
)

func validateCommandResponse(nodeID util.UUID, m *cp.AgentMessage) (bool, error) {
	switch m.GetType() {
	case "server_config_apply_result", "agent_settings_result", "runtime_command_result", "auth_refresh_result":
	default:
		return false, nil
	}
	id := protocol.UUIDValue(m.GetRequestId())
	if id.IsZero() {
		return true, errors.New("response request ID is required")
	}
	var status string
	switch m.GetType() {
	case "server_config_apply_result":
		r := m.GetServerConfigApplyResult()
		if r == nil || protocol.UUIDValue(r.NodeId) != nodeID || protocol.UUIDValue(r.CorrelationId) != id {
			return true, errors.New("server config response identity mismatch")
		}
		status = r.Status
	case "agent_settings_result":
		r := m.GetAgentSettingsResult()
		if r == nil {
			return true, errors.New("missing agent settings result")
		}
		status = r.Status
		if status == "applied" && r.AppliedRevision == 0 {
			return true, errors.New("missing applied settings revision")
		}
	case "runtime_command_result":
		r := m.GetRuntimeCommandResult()
		if r == nil || protocol.UUIDValue(r.CommandId) != id {
			return true, errors.New("runtime response identity mismatch")
		}
		status = r.Status
	case "auth_refresh_result":
		r := m.GetAuthRefreshResult()
		if r == nil || protocol.UUIDValue(r.NodeId) != nodeID || r.AppliedSnapshotVersionMs < 0 {
			return true, errors.New("auth response identity mismatch")
		}
		status = r.Status
	default:
		return false, nil
	}
	switch status {
	case "ok", "applied", "skipped", "expired", "error", "failed":
		return true, nil
	default:
		return true, errors.New("invalid agent result status")
	}
}

// PrepareIncoming accounts for receiver-side processing, not the agent outcome.
func (s *AgentServer[Resp, ManifestResp]) PrepareIncoming(ctx context.Context, node *StreamNode[*cp.AgentMessage, *Resp], msg *cp.AgentMessage) (*cp.AgentMessage, bool) {
	recognized, err := validateCommandResponse(node.NodeID(), msg)
	if err != nil {
		slog.Warn("invalid agent response", "error", err)
		return nil, false
	}
	if !recognized {
		return msg, true
	}
	if node.InstallationID().IsZero() {
		return nil, false
	}
	id := protocol.UUIDValue(msg.GetRequestId())
	_, claimed, err := queue.AcquireProcessing(ctx, s.results, node.InstallationID(), id, msg.GetType())
	if err != nil {
		slog.Warn("cannot claim agent response", "error", err)
		return nil, false
	}
	if !claimed {
		// A terminal receipt has no wire response.
		return nil, false
	}
	defer queue.ReleaseIncomplete(s.results, node.InstallationID(), id)
	node.mu.Lock()
	ch := node.pending[id]
	delivered := false
	if ch != nil {
		select {
		case ch <- msg:
			delivered = true
		default:
		}
	}
	node.mu.Unlock()
	if delivered {
		if err := s.results.CompleteProcessing(ctx, node.InstallationID(), id, msg.GetType(), queue.StatusSucceeded, nil, ""); err != nil {
			slog.Warn("cannot complete agent response processing", "error", err)
		}
	}
	return nil, false
}
