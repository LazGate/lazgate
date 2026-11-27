package hysteria

import (
	"context"
	"errors"
	"strings"

	"golang.org/x/crypto/ssh"

	"laz/internal/common/util"
	"laz/internal/server/agent/hysteria/native"
	agentprovisioning "laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
)

const (
	StepTypeUninstallCleanup = "hysteria.uninstall.cleanup"
)

type NodeSoftDeleter interface {
	GetNode(id util.UUID) (model.Node, error)
	GetActiveNodeInstance(nodeID util.UUID) (model.NodeInstance, error)
	SoftDeleteNode(id util.UUID) (model.Node, error)
}

type UninstallState struct {
	EventPrincipal util.UUID          `json:"event_principal"`
	NodeID         util.UUID          `json:"node_id"`
	Node           model.Node         `json:"node"`
	Instance       model.NodeInstance `json:"instance"`
	ServiceName    string             `json:"service_name"`
}

func (i *Installer) PrepareHysteria2Uninstall(nodeID util.UUID) (UninstallState, error) {
	store, ok := i.store.(NodeSoftDeleter)
	if !ok {
		return UninstallState{}, errors.New("удаление сервера не настроено")
	}
	node, err := store.GetNode(nodeID)
	if err != nil {
		return UninstallState{}, err
	}
	if node.Type != model.NodeTypeNativeHy2 {
		return UninstallState{}, errors.New("операция доступна только для native Hysteria2 серверов")
	}
	instance, err := store.GetActiveNodeInstance(node.ID)
	if err != nil {
		return UninstallState{}, err
	}
	if strings.TrimSpace(instance.Host) == "" || strings.TrimSpace(instance.SSHKey) == "" {
		return UninstallState{}, errors.New("SSH-доступ к серверу не настроен")
	}
	serviceName := "hysteria-server"
	return UninstallState{NodeID: node.ID, Node: node, Instance: instance, ServiceName: serviceName}, nil
}

func (i *Installer) SoftDeletePreparedNode(state UninstallState) (model.Node, error) {
	store, ok := i.store.(NodeSoftDeleter)
	if !ok {
		return model.Node{}, errors.New("удаление сервера не настроено")
	}
	return store.SoftDeleteNode(state.NodeID)
}

func (i *Installer) ExecuteHysteriaUninstallStep(ctx context.Context, stepType string, state UninstallState) error {
	switch stepType {
	case StepTypeUninstallCleanup:
		return i.withNodeSSH(ctx, state.Instance, func(conn *ssh.Client) error {
			client := native.New(native.Options{})
			if err := client.RemoveWeb(ctx, conn); err != nil {
				return err
			}
			return client.RemoveInstallation(ctx, conn, state.ServiceName)
		})
	default:
		return errors.New("неизвестный шаг удаления Hysteria2 VPS")
	}
}

func (i *Installer) withNodeSSH(ctx context.Context, instance model.NodeInstance, fn func(*ssh.Client) error) error {
	conn, err := agentprovisioning.DialSSH(ctx, agentprovisioning.SSHConfig{Trust: i.store, Host: instance.Host, Port: instance.SSHPort, User: instance.SSHUser, PrivateKey: instance.SSHKey})
	if err != nil {
		return err
	}
	defer conn.Close()
	return fn(conn)
}
