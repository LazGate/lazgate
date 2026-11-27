package model

import (
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/util"
)

type PendingAgentSettings struct {
	InstallationID util.UUID
	NodeID         util.UUID
	NodeName       string
	NodeType       NodeType
	Settings       *cp.AgentSettings
}
