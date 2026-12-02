package amnezia

import (
	"encoding/json"
	"errors"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

func InstallationCleanupTarget(seed json.RawMessage) (operations.InstallationCleanupTarget, error) {
	var s AWGState
	if err := json.Unmarshal(seed, &s); err != nil {
		return operations.InstallationCleanupTarget{}, errors.New("invalid saved Amnezia installation")
	}
	return operations.InstallationCleanupTarget{
		Node:           model.Node{ID: s.Identity.NodeID, Name: s.Input.NodeName, Type: model.NodeTypeNativeAmneziaWG},
		Instance:       model.NodeInstance{ID: s.Identity.NodeInstanceID, NodeID: s.Identity.NodeID, Host: s.Input.SSHHost, SSHPort: s.Input.SSHPort, SSHUser: awgAdmin, SSHKey: s.Identity.PrivateKey},
		InstallationID: s.Identity.InstallationID,
	}, nil
}
