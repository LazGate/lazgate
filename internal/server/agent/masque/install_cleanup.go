package masque

import (
	"encoding/json"
	"errors"
	"laz/internal/server/agent/masque/native"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

func InstallationCleanupTarget(seed json.RawMessage) (operations.InstallationCleanupTarget, error) {
	var s installState
	if err := json.Unmarshal(seed, &s); err != nil {
		return operations.InstallationCleanupTarget{}, errors.New("invalid saved MASQUE installation")
	}
	return operations.InstallationCleanupTarget{
		Node:           model.Node{ID: s.NodeID, Name: s.Input.NodeName, Type: model.NodeTypeNativeMasque},
		Instance:       model.NodeInstance{ID: s.InstanceID, NodeID: s.NodeID, Host: s.Input.SSHHost, SSHPort: s.Input.SSHPort, SSHUser: native.AgentUser, SSHKey: s.SSHKey},
		InstallationID: s.InstallationID,
	}, nil
}
