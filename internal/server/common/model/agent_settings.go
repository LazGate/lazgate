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
	Previous       *cp.AgentSettings `json:",omitempty"`
	Settings       *cp.AgentSettings
}
