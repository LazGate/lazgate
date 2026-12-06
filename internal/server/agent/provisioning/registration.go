package provisioning

import (
	"errors"
	"fmt"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

// RegistrationStore returns decrypted management credentials. The existing
// atomic create remains responsible for creating the three related identities.
type RegistrationStore interface {
	CreateNodeWithInstanceAndAgentInstallation(model.Node, model.NodeInstance, model.AgentInstallation) (model.Node, model.NodeInstance, model.AgentInstallation, error)
	GetNode(util.UUID) (model.Node, error)
	GetNodeInstance(util.UUID) (model.NodeInstance, error)
	GetAgentInstallation(util.UUID) (model.AgentInstallation, error)
}

// EnsureRegistration permits redelivery only for the exact persisted identity.
// A partial or different identity is never repaired by overwriting credentials.
func EnsureRegistration(st RegistrationStore, node model.Node, instance model.NodeInstance, installation model.AgentInstallation, replaced ...util.UUID) (model.Node, model.NodeInstance, model.AgentInstallation, error) {
	if node.ID.IsZero() || instance.ID.IsZero() || installation.ID.IsZero() {
		return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, errors.New("persistent installation identifiers are required")
	}
	if instance.SSHPort == 0 {
		instance.SSHPort = 22
	}
	stored, err := st.GetNode(node.ID)
	if errors.Is(err, storageerrors.ErrNotFound) {
		var created model.Node
		var host model.NodeInstance
		var agent model.AgentInstallation
		created, host, agent, err = st.CreateNodeWithInstanceAndAgentInstallation(node, instance, installation)
		if err == nil {
			return created, host, agent, nil
		}
		// Includes a committed create whose acknowledgement was lost.
		createErr := err
		stored, err = st.GetNode(node.ID)
		if err != nil {
			return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, fmt.Errorf("create installation identity: %w", createErr)
		}
	}
	if err != nil {
		return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, fmt.Errorf("read installation identity: %w", err)
	}
	host, err := st.GetNodeInstance(instance.ID)
	if err != nil {
		return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, fmt.Errorf("read installation host: %w", err)
	}
	agent, err := st.GetAgentInstallation(installation.ID)
	if errors.Is(err, storageerrors.ErrNotFound) && len(replaced) == 1 && !replaced[0].IsZero() {
		replacement, ok := st.(interface {
			ReplaceAgentInstallation(util.UUID, model.AgentInstallation) error
		})
		if !ok {
			return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, errors.New("replacement registration unavailable")
		}
		if host.NodeID != node.ID || host.ID != instance.ID || host.Host != instance.Host || host.SSHUser != instance.SSHUser || host.SSHKey != instance.SSHKey {
			return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, errors.New("replacement management identity differs")
		}
		if err = replacement.ReplaceAgentInstallation(replaced[0], installation); err != nil {
			return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, err
		}
		agent, err = st.GetAgentInstallation(installation.ID)
	}
	if err != nil {
		return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, fmt.Errorf("read agent identity: %w", err)
	}
	if stored.ID != node.ID || stored.Type != node.Type || stored.Name != node.Name || stored.Region != node.Region || stored.Status != model.StatusActive ||
		host.ID != instance.ID || host.NodeID != node.ID || host.Host != instance.Host || host.SSHPort != instance.SSHPort || host.SSHUser != instance.SSHUser || host.SSHKey != instance.SSHKey || host.Status != model.StatusActive ||
		agent.ID != installation.ID || agent.NodeInstanceID != instance.ID || agent.AgentType != installation.AgentType || agent.CertificateFingerprintSHA256 != installation.CertificateFingerprintSHA256 || agent.CertificateSerial != installation.CertificateSerial || agent.Status != model.StatusActive {
		return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, errors.New("saved installation identity differs from the requested identity")
	}
	return stored, host, agent, nil
}
