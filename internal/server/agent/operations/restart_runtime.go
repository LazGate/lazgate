package operations

import (
	"context"
	"errors"
	"log/slog"
	"time"

	pb "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/diagnostics"
	"laz/internal/common/protocol"
	agentcommon "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
)

func NewRestartHandler(requesters map[model.NodeType]agentcommon.RuntimeRequester) RestartHandler {
	return func(ctx context.Context, p RestartPayload) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		command := &pb.RuntimeCommand{Id: protocol.ToProtoUUID(p.ID), Type: p.Command, ExpiresMs: p.Deadline.UnixMilli()}
		requester := requesters[p.NodeType]
		if requester == nil {
			return "This protocol does not support restarting from the panel", nil
		}
		response, err := requester.RequestRuntime(ctx, p.NodeID, p.ID, "runtime_command", command)

		if err != nil {
			return "", err
		}
		result := response.GetRuntimeCommandResult()
		commandID, decodeErr := protocol.FromProtoUUID(result.GetCommandId())
		if decodeErr != nil || commandID != p.ID {
			return "", errors.New("invalid VPN restart acknowledgement")
		}
		if result.GetStatus() == "ok" {
			return "", nil
		}
		if result.GetStatus() == "skipped" {
			return "Время ожидания перезапуска истекло", nil
		}
		slog.Warn("VPN restart rejected", "operation_id", p.ID, "error", diagnostics.Text(result.GetError()))
		return "VPN-сервис не удалось перезапустить. Проверьте логи VPN", nil
	}
}
