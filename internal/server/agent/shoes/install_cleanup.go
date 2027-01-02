package shoes

import (
	"encoding/json"
	"errors"

	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

func InstallationCleanupTarget(seed json.RawMessage) (operations.InstallationCleanupTarget, error) {
	var s installState
	if err := json.Unmarshal(seed, &s); err != nil {
		return operations.InstallationCleanupTarget{}, errors.New("invalid saved Shoes installation")
	}
	return operations.InstallationCleanupTarget{
		Node:           model.Node{ID: s.NodeID, Name: s.Input.NodeName, Type: model.NodeTypeNativeShoes},
		Instance:       model.NodeInstance{ID: s.InstanceID, NodeID: s.NodeID, Host: s.Input.SSHHost, SSHPort: s.Input.SSHPort, SSHUser: AgentUser, SSHKey: s.SSHKey},
		InstallationID: s.InstallationID,
	}, nil
}
