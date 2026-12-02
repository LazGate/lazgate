package hysteria

import (
	"encoding/json"
	"errors"
	"laz/internal/server/agent/hysteria/native"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
	"strings"
)

func InstallationCleanupTarget(seed json.RawMessage) (operations.InstallationCleanupTarget, error) {
	var s InstallState
	if err := json.Unmarshal(seed, &s); err != nil {
		return operations.InstallationCleanupTarget{}, errors.New("invalid saved Hysteria installation")
	}
	return operations.InstallationCleanupTarget{
		Node:           model.Node{ID: s.NodeID, Name: s.Input.NodeName, Type: model.NodeTypeNativeHy2},
		Instance:       model.NodeInstance{ID: s.NodeInstanceID, NodeID: s.NodeID, Host: s.Input.SSHHost, SSHPort: s.Input.SSHPort, SSHUser: native.AgentUser, SSHKey: s.PrivateKey},
		InstallationID: s.InstallationID,
	}, nil
}

// PrepareInstallationCleanup does not require node/agent registration: identities
// and access are recovered from an already persisted installation operation.
func PrepareInstallationCleanup(target operations.InstallationCleanupTarget) (UninstallState, error) {
	if _, err := cleanupComponent(target.Node.Type); err != nil {
		return UninstallState{}, err
	}
	if target.Node.ID.IsZero() || target.Instance.ID.IsZero() || target.InstallationID.IsZero() || target.Instance.NodeID != target.Node.ID {
		return UninstallState{}, errors.New("saved installation identity is incomplete")
	}
	if strings.TrimSpace(target.Instance.Host) == "" || strings.TrimSpace(target.Instance.SSHUser) == "" || (strings.TrimSpace(target.Instance.SSHKey) == "" && target.Password == "") {
		return UninstallState{}, errors.New("saved installation SSH access is unavailable")
	}
	return UninstallState{NodeID: target.Node.ID, Node: target.Node, Instance: target.Instance, InstallationID: target.InstallationID, SSHPassword: target.Password}, nil
}
