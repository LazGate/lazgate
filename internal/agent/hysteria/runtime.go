package hysteria

import (
	"context"
	agentcommon "laz/internal/agent/common"
	"laz/internal/common/protocol"
)

func newRuntimeExecutor(vpn *localVPN) *agentcommon.CommandExecutor {
	return &agentcommon.CommandExecutor{
		UnsupportedMessage: "unsupported command",
		Handlers: map[string]agentcommon.RuntimeHandler{
			protocol.RestartVPN:  vpn.Restart,
			protocol.CollectLogs: vpn.Logs,
			protocol.DumpStreams: vpn.DumpStreams,
		},
	}
}

func (f *localVPN) Restart(ctx context.Context) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Client.Restart(ctx)
}

func (f *localVPN) SetRunning(ctx context.Context, running bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Client.SetRunning(ctx, running)
}
