package native

import (
	"context"

	agentprovisioning "laz/internal/server/agent/provisioning"
)

// Options supplies native command execution dependencies.
type Options struct {
	SSH     agentprovisioning.SSHConfig
	Execute func(context.Context, string) (string, error)
}
