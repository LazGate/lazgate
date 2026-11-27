package amnezia

import (
	"context"
	agentcommon "laz/internal/agent/common"
	"laz/internal/common/protocol"
)

type RuntimeTools interface {
	Logs(context.Context) (string, error)
	Restart(context.Context) error
}

func newRuntimeExecutor(tools RuntimeTools) *agentcommon.CommandExecutor {
	executor := &agentcommon.CommandExecutor{UnsupportedMessage: "unsupported AmneziaWG command"}
	if tools == nil {
		executor.UnavailableMessage = "AmneziaWG tools are not configured"
		return executor
	}
	executor.Handlers = map[string]agentcommon.RuntimeHandler{
		protocol.CollectLogs: tools.Logs,
		protocol.RestartVPN: func(ctx context.Context) (string, error) {
			if err := tools.Restart(ctx); err != nil {
				return "", err
			}
			return "AmneziaWG service restarted", nil
		},
	}
	return executor
}

func (f *localVPN) Restart(ctx context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.ValidateAndPersistSnapshot(); err != nil {
		return err
	}
	if err := f.Client.Restart(ctx); err != nil {
		return err
	}
	return f.restore(ctx)
}

func (f *localVPN) SetRunning(ctx context.Context, running bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.Client.SetRunning(ctx, running); err != nil {
		return err
	}
	if running {
		return f.restore(ctx)
	}
	return nil
}
