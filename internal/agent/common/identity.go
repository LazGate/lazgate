package common

import (
	"laz/internal/common/util"
	"log/slog"
)

// Identity is the immutable runtime identity shared by all agent components.
type Identity struct {
	NodeID         util.UUID
	InstallationID util.UUID
	AgentType      string
}

func (i Identity) Logger() *slog.Logger {
	return slog.Default().With("node_id", i.NodeID, "agent_type", i.AgentType)
}
