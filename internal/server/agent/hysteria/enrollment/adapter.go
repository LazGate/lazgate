package enrollment

import (
	"fmt"

	"golang.org/x/crypto/bcrypt"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type Store interface {
	GetHysteria2NodeConfig(util.UUID) (model.Hysteria2NodeConfig, error)
}

type Adapter struct {
	Store       Store
	NewPassword func() (string, error)
}

func (a Adapter) Prepare(node model.Node, connection model.Connection) (model.ConnectionBundle, error) {
	_, err := a.Store.GetHysteria2NodeConfig(connection.NodeID)
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	password, err := a.NewPassword()
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return model.ConnectionBundle{}, fmt.Errorf("hash Hysteria password: %w", err)
	}
	return model.ConnectionBundle{Connection: connection, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: password, PasswordHash: string(passwordHash)}}, nil
}
