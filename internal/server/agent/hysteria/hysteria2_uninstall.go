package hysteria

import (
	"context"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"

	"laz/internal/common/util"
	agentprovisioning "laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/model"
)

const (
	StepTypeUninstallCleanup = "hysteria.uninstall.cleanup"
	StepTypeUninstallAdopt   = "vpn.cleanup.adopt"
)

type NodeInstallationReader interface {
	GetNode(id util.UUID) (model.Node, error)
	GetActiveNodeInstance(nodeID util.UUID) (model.NodeInstance, error)
	GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error)
}

type UninstallState struct {
	SSHPassword    string             `json:"ssh_password,omitempty"`
	EventPrincipal util.UUID          `json:"event_principal"`
	NodeID         util.UUID          `json:"node_id"`
	Node           model.Node         `json:"node"`
	Instance       model.NodeInstance `json:"instance"`
	ServiceName    string             `json:"service_name"`
	InstallationID util.UUID          `json:"installation_id"`
}

func (i *Installer) PrepareHysteria2Uninstall(nodeID util.UUID) (UninstallState, error) {
	store, ok := i.store.(NodeInstallationReader)
	if !ok {
		return UninstallState{}, errors.New("удаление сервера не настроено")
	}
	node, err := store.GetNode(nodeID)
	if err != nil {
		return UninstallState{}, err
	}
	if _, err := cleanupComponent(node.Type); err != nil {
		return UninstallState{}, errors.New("очистка доступна только для native VPN серверов")
	}
	instance, err := store.GetActiveNodeInstance(node.ID)
	if err != nil {
		return UninstallState{}, err
	}
	if strings.TrimSpace(instance.Host) == "" || strings.TrimSpace(instance.SSHKey) == "" {
		return UninstallState{}, errors.New("SSH-доступ к серверу не настроен")
	}
	agent, err := store.GetActiveAgentInstallation(instance.ID)
	if err != nil {
		return UninstallState{}, err
	}
	serviceName := "hysteria-server"
	return UninstallState{NodeID: node.ID, Node: node, Instance: instance, ServiceName: serviceName, InstallationID: agent.ID}, nil
}

func (i *Installer) SoftDeletePreparedNode(state UninstallState) (model.Node, error) {
	store, ok := i.store.(interface {
		SoftDeleteNode(util.UUID) (model.Node, error)
	})
	if !ok {
		return model.Node{}, errors.New("удаление сервера не настроено")
	}
	return store.SoftDeleteNode(state.NodeID)
}

func (i *Installer) ExecuteHysteriaUninstallStep(ctx context.Context, stepType string, state UninstallState) error {
	switch stepType {
	case StepTypeUninstallCleanup, StepTypeUninstallAdopt:
		return i.withNodeSSH(ctx, state.Instance, state.SSHPassword, func(conn *ssh.Client) error {
			component, err := cleanupComponent(state.Node.Type)
			if err != nil {
				return err
			}
			if stepType == StepTypeUninstallAdopt {
				script, err := uninstall.AdoptScript(component, state.InstallationID)
				if err != nil {
					return err
				}
				_, err = agentprovisioning.RunSSH(ctx, conn, "sudo -n sh -c "+agentprovisioning.ShellQuote(script))
				return err
			}
			return agentprovisioning.RunUninstall(ctx, conn, component, state.InstallationID)

		})
	default:
		return errors.New("неизвестный шаг очистки VPN на VPS")
	}
}

func (i *Installer) withNodeSSH(ctx context.Context, instance model.NodeInstance, password string, fn func(*ssh.Client) error) error {
	conn, err := agentprovisioning.DialSSH(ctx, agentprovisioning.SSHConfig{Trust: i.store, Host: instance.Host, Port: instance.SSHPort, User: instance.SSHUser, PrivateKey: instance.SSHKey, Password: password})
	if err != nil {
		return err
	}
	defer conn.Close()
	return fn(conn)
}

func cleanupComponent(typ model.NodeType) (uninstall.Component, error) {
	switch typ {
	case model.NodeTypeNativeHy2:
		return uninstall.Hysteria, nil
	case model.NodeTypeNativeAmneziaWG:
		return uninstall.Amnezia, nil
	case model.NodeTypeNativeMasque:
		return uninstall.Masque, nil
	}
	return "", errors.New("unsupported VPN installation")
}
