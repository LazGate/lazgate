package hysteria

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/server/common/storageerrors"
	"time"

	commonproto "laz/generated/nodeproto/agentcommon"

	hysteriaproto "laz/generated/nodeproto/hysteria"

	digest "laz/internal/common/digest"
	"laz/internal/common/protocol"

	hy2config "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/util"

	hysteriasettings "laz/internal/server/agent/hysteria/settings"

	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/model"
)

type SettingsStore interface {
	hysteriasettings.Store
	GetHysteriaFileSet(digest.SHA256) (model.HysteriaFileSet, error)
}
type SettingsOperation struct {
	Store SettingsStore
	Hub   *Hub
}

func (s SettingsOperation) Matches(p workqueue.SettingsUpdate) bool { return p.Hysteria != nil }
func (s SettingsOperation) PrepareNetwork(p *workqueue.SettingsUpdate, enabled bool) (string, error) {
	c := *p.Hysteria
	settings, err := hysteriasettings.Settings(c)
	if err != nil {
		return "Не удалось прочитать настройки Hysteria2", nil
	}
	hy2config.SetOutgoingIPv6(&settings, enabled)
	if err = hy2config.Validate(settings); err != nil {
		return err.Error(), nil
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return "", err
	}
	c.SettingsJSON = string(raw)
	p.Hysteria = &c
	return "", nil
}
func (s SettingsOperation) PrepareFirewall(ctx context.Context, p workqueue.SettingsUpdate) (string, error) {
	return provisioning.ApplyRecoverableVPNSettings(ctx, s.Store, uninstall.Hysteria, p.NodeID, p.RecoveryID(), false, true, func(ctx context.Context) (string, error) {
		_, err := s.prepareFirewall(ctx, p, false)
		return "", err
	})
}

func (s SettingsOperation) Apply(ctx context.Context, requestID util.UUID, p workqueue.SettingsUpdate, rollback bool) (reason string, err error) {
	return provisioning.ApplyRecoverableVPNSettings(ctx, s.Store, uninstall.Hysteria, p.NodeID, p.RecoveryID(), rollback, p.DeferRecoveryCommit || len(p.Related) > 0, func(ctx context.Context) (string, error) {
		if rollback || !p.FirewallPrepared {
			if _, err := s.prepareFirewall(ctx, p, rollback); err != nil {
				return "", err
			}
		}
		return s.apply(ctx, requestID, p, rollback, false)
	})
}

func (s SettingsOperation) SettingsRecovery(ctx context.Context, p workqueue.SettingsUpdate, action string) (string, error) {
	return provisioning.RunVPNSettingsRecovery(ctx, s.Store, uninstall.Hysteria, p.NodeID, p.RecoveryID(), action)
}

// ConfirmInstalled requests a new correlated ACK from the current agent stream.
func (s SettingsOperation) ConfirmInstalled(ctx context.Context, nodeID, operationID util.UUID) error {
	c, err := s.Store.GetHysteria2NodeConfig(nodeID)
	if err != nil {
		return err
	}
	return s.confirmConfiguration(ctx, c, operationID)
}

// ConfirmConfiguration acknowledges the exact revision read by the installer.
func (s SettingsOperation) ConfirmConfiguration(ctx context.Context, config model.Hysteria2NodeConfig) error {
	return s.confirmConfiguration(ctx, config, util.UUID{})
}

func (s SettingsOperation) confirmConfiguration(ctx context.Context, config model.Hysteria2NodeConfig, operationID util.UUID) error {
	reason, err := s.apply(ctx, util.New(), workqueue.SettingsUpdate{NodeID: config.NodeID, OperationID: operationID, Hysteria: &config}, false, true)
	if err != nil {
		return err
	}
	if reason != "" {
		return fmt.Errorf("%s", reason)
	}
	return nil
}

func (s SettingsOperation) apply(ctx context.Context, requestID util.UUID, p workqueue.SettingsUpdate, rollback, confirm bool) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var response *commonproto.AgentMessage
	var err error
	c := p.Hysteria
	if rollback {
		c = p.PreviousHysteria
	}
	settings, e := hysteriasettings.Settings(*c)
	if e != nil {
		return "Не удалось прочитать настройки Hysteria2", nil
	}
	raw, e := json.Marshal(settings)
	if e != nil {
		return "", e
	}
	config := &hysteriaproto.ServerConfig{EndpointHost: c.EndpointHost, SettingsJson: raw}
	if !c.MasqueradeFileSetID.IsZero() && settings.Masquerade.Type == "file" {
		bundle, e := s.Store.GetHysteriaFileSet(c.MasqueradeFileSetID)
		if errors.Is(e, storageerrors.ErrNotFound) {
			return "Не найден архив файлов маскировки", nil
		}
		if e != nil {
			return "", e
		}
		config.MasqueradeFilesetId = protocol.ToProtoHash(bundle.ID)
		config.MasqueradeArchive, e = base64.StdEncoding.DecodeString(bundle.Archive)
		if e != nil {
			return "Архив файлов маскировки повреждён", nil
		}
	}
	command := &hysteriaproto.EditServerConfig{NodeId: protocol.ToProtoUUID(p.NodeID), Revision: uint64(max(c.ConfigVersionMS, 1)), ServerConfig: config}
	response, err = s.Hub.Request(ctx, p.NodeID, requestID, &hysteriaproto.ServerMessage{Type: "edit_server_config", RequestId: protocol.ToProtoUUID(requestID), EditServerConfig: command})

	if err != nil {
		return "", err
	}
	reason, err := workqueue.ValidateSettingsResponse(response, requestID, p)
	if err == nil && reason == "" && confirm {
		result := response.GetServerConfigApplyResult()
		expected := uint64(max(c.ConfigVersionMS, 1))
		if result.GetDesiredRevision() != expected || result.GetAppliedRevision() != expected {
			return "", errors.New("agent acknowledged a different configuration revision")
		}
	}
	return reason, err
}
func (s SettingsOperation) Publish(p workqueue.SettingsUpdate) (string, error) {
	current, err := s.Store.GetHysteria2NodeConfig(p.NodeID)
	if err != nil {
		return "", err
	}
	c := *p.Hysteria
	if current.ConfigVersionMS == c.ConfigVersionMS {
		return "", nil
	}
	c.AppliedConfigVersionMS = c.ConfigVersionMS
	err = hysteriasettings.Publish(s.Store, c, p.PreviousHysteria.ConfigVersionMS, p.Network)
	if err != nil {
		return "", err
	}
	return "", nil
}
