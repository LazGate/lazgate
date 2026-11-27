package enrollment

import (
	"laz/internal/common/util"
	masquesettings "laz/internal/server/agent/masque/settings"
	"laz/internal/server/common/model"
	"laz/internal/server/subscriptions"
)

type Store interface {
	GetMasqueNodeConfig(util.UUID) (model.MasqueNodeConfig, error)
}

type Adapter struct {
	Store       Store
	NewPassword func() (string, error)
}

func (a Adapter) Prepare(node model.Node, connection model.Connection) (model.ConnectionBundle, error) {
	c, err := a.Store.GetMasqueNodeConfig(connection.NodeID)
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	m, err := masquesettings.NewMaterial(c, connection.ID, a.NewPassword)
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	configs, err := subscriptions.Masque(c, m, subscriptions.ConfigName(node, connection.Name))
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	return model.ConnectionBundle{ExpectedNodeConfigVersionMS: c.ConfigVersionMS, Connection: connection, MasqueMaterial: &m, Configs: configs}, nil
}
