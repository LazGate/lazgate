package cascade

import (
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
)

// Store declares the persistence operations required by this consumer.
type Store interface {
	provisioning.NodeSSHStore
	GetAmneziaWGConnectionMaterial(connectionID util.UUID) (model.AmneziaWGConnectionMaterial, error)
	GetAmneziaWGNodeConfig(nodeID util.UUID) (model.AmneziaWGNodeConfig, error)
	GetConnection(id util.UUID) (model.Connection, error)
	GetHysteria2ConnectionMaterial(connectionID util.UUID) (model.Hysteria2ConnectionMaterial, error)
	GetHysteria2NodeConfig(nodeID util.UUID) (model.Hysteria2NodeConfig, error)
	GetMasqueNodeConfig(util.UUID) (model.MasqueNodeConfig, error)
	GetNode(id util.UUID) (model.Node, error)
}
