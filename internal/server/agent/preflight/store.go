package preflight

import (
	"laz/internal/common/util"
	amneziasettings "laz/internal/server/agent/amnezia/settings"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
)

// Store declares the persistence operations required by this consumer.
type Store interface {
	amneziasettings.Store
	provisioning.NodeSSHStore
	GetHysteria2NodeConfig(nodeID util.UUID) (model.Hysteria2NodeConfig, error)
	GetMasqueNodeConfig(util.UUID) (model.MasqueNodeConfig, error)
	GetNode(id util.UUID) (model.Node, error)
	ListNodes() []model.Node
}
