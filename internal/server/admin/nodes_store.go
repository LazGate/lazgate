package admin

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// NodeStore declares the persistence operations required by this consumer.
type NodeStore interface {
	ListActiveNodeInstanceViews() ([]model.NodeInstance, error)
	ListNodeRuntimesChecked() ([]model.NodeRuntime, error)
	NodeOnlineCounts() (map[util.UUID]int, error)
	GetActiveNodeInstance(nodeID util.UUID) (model.NodeInstance, error)
	GetNodeRuntime(agentInstallationID util.UUID) (model.NodeRuntime, error)
	ListAgentInstallations() []model.AgentInstallation
	ListNodeOnlineConnections(nodeInstanceID util.UUID) []model.NodeOnlineConnection
	ListNodes() []model.Node
}
