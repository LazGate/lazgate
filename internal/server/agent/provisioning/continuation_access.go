package provisioning

import (
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

// CurrentInstallationAccess refreshes management access, never the installation
// identity. A replacement installation must not inherit an old queued action.
func CurrentInstallationAccess(store any, node, instance, installation util.UUID, saved SSHConfig, replaced ...util.UUID) (SSHConfig, error) {
	st, ok := store.(interface {
		GetNode(util.UUID) (model.Node, error)
		GetActiveNodeInstance(util.UUID) (model.NodeInstance, error)
		GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error)
	})
	if !ok {
		return saved, nil
	}
	_, err := st.GetNode(node)
	if errors.Is(err, storageerrors.ErrNotFound) {
		return saved, nil
	} // reserved, not registered yet
	if err != nil {
		return SSHConfig{}, err
	}
	active, err := st.GetActiveNodeInstance(node)
	if err != nil {
		return SSHConfig{}, err
	}
	agent, err := st.GetActiveAgentInstallation(active.ID)
	if err != nil {
		return SSHConfig{}, err
	}
	replacement := false
	for _, id := range replaced {
		if !id.IsZero() && agent.ID == id {
			replacement = true
		}
	}
	if active.ID != instance || (agent.ID != installation && !replacement) || agent.NodeInstanceID != instance {
		return SSHConfig{}, errors.New("Операция заменена более новой установкой; старые команды запрещены")
	}
	saved.Host = active.Host
	saved.Port = active.SSHPort
	saved.User = active.SSHUser
	saved.PrivateKey = active.SSHKey
	saved.Password = ""
	return saved, nil
}
