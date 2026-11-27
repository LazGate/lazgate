package common

import (
	"context"
	pb "laz/generated/nodeproto/agentcommon"
	"time"
)

type RuntimeHandler func(context.Context) (string, error)

// CommandExecutor owns command validation and result formatting, not VPN operations.
type CommandExecutor struct {
	Handlers           map[string]RuntimeHandler
	UnsupportedMessage string
	UnavailableMessage string
}

func (e *CommandExecutor) Execute(ctx context.Context, cmd *pb.RuntimeCommand) *pb.RuntimeCommandResult {
	if cmd == nil {
		return &pb.RuntimeCommandResult{Status: "error", Error: "empty command"}
	}
	result := &pb.RuntimeCommandResult{CommandId: cmd.Id}
	if cmd.ExpiresMs > 0 && time.Now().UnixMilli() > cmd.ExpiresMs {
		result.Status, result.Error = "skipped", "command expired"
		return result
	}
	result.Status = "unsupported"
	if e == nil {
		result.Error = "runtime tools are not configured"
		return result
	}
	if e.UnavailableMessage != "" {
		result.Error = SanitizeMessage(e.UnavailableMessage)
		return result
	}
	handler := e.Handlers[cmd.Type]
	if handler == nil {
		result.Error = SanitizeMessage(e.UnsupportedMessage)
		return result
	}
	message, err := handler(ctx)
	if err != nil {
		result.Status, result.Error = "error", SanitizeMessage(err.Error())
		return result
	}
	result.Status, result.Message = "ok", SanitizeMessage(message)
	return result
}
