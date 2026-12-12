package masque

import (
	"context"
	"fmt"
	pb "laz/generated/nodeproto/masque"
	"laz/internal/common/protocol"
	cfg "laz/internal/common/protocol/masque/config"
	"laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/agent/masque/settings"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/model"
	"time"
)

type SettingsStore interface {
	GetNode(util.UUID) (model.Node, error)
	GetMasqueNodeConfig(util.UUID) (model.MasqueNodeConfig, error)
	ListMasqueConfigSources(util.UUID) ([]model.MasqueConfigSource, error)
	UpdateMasqueNodeConfig(model.MasqueNodeConfig, int64, []model.MasqueConnectionMaterial, *provisioning.NetworkSettings) error
}
type SettingsOperation struct {
	Store               SettingsStore
	Hub                 *Hub
	CertificateFirewall func(context.Context, util.UUID, string) error
	Certificate         func(context.Context, util.UUID, string) error
}

func (s SettingsOperation) Matches(p operations.SettingsUpdate) bool { return p.Masque != nil }
func (s SettingsOperation) PrepareNetwork(p *operations.SettingsUpdate, enabled bool) (string, error) {
	p.Masque.OutgoingIPv6 = enabled
	return "", nil
}
func (s SettingsOperation) PrepareFirewall(ctx context.Context, p operations.SettingsUpdate) (string, error) {
	return provisioning.ApplyRecoverableVPNSettings(ctx, s.Store, uninstall.Masque, p.NodeID, p.RecoveryID(), false, true, func(ctx context.Context) (string, error) {
		if s.CertificateFirewall != nil && (p.Resuming || p.PreviousMasque != nil && p.Masque.EndpointHost != p.PreviousMasque.EndpointHost) {
			if err := s.CertificateFirewall(ctx, p.NodeID, p.Masque.EndpointHost); err != nil {
				return "", err
			}
		}
		_, err := s.prepareFirewall(ctx, p, false)
		return "", err
	})
}

func (s SettingsOperation) Apply(ctx context.Context, id util.UUID, p operations.SettingsUpdate, rollback bool) (reason string, err error) {
	c := p.Masque
	if rollback {
		c = p.PreviousMasque
	}
	if c == nil {
		return "В операции отсутствуют настройки VPN", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	return provisioning.ApplyRecoverableVPNSettings(ctx, s.Store, uninstall.Masque, p.NodeID, p.RecoveryID(), rollback, p.DeferRecoveryCommit || len(p.Related) > 0, func(ctx context.Context) (string, error) {
		if p.Resuming || p.PreviousMasque != nil && p.Masque.EndpointHost != p.PreviousMasque.EndpointHost {
			if !p.FirewallPrepared && s.CertificateFirewall != nil {
				if err := s.CertificateFirewall(ctx, p.NodeID, c.EndpointHost); err != nil {
					return "", err
				}
			}
			if err := s.Certificate(ctx, p.NodeID, c.EndpointHost); err != nil {
				return "", fmt.Errorf("Не удалось подготовить сертификат для публичного домена: %w", err)
			}
		}
		if rollback || !p.FirewallPrepared {
			if _, err := s.prepareFirewall(ctx, p, rollback); err != nil {
				return "", err
			}
		}
		response, err := s.Hub.Request(ctx, p.NodeID, id, &pb.ServerMessage{Type: "edit_server_config", RequestId: protocol.ToProtoUUID(id), EditServerConfig: &pb.EditServerConfig{NodeId: protocol.ToProtoUUID(p.NodeID), Revision: uint64(max(c.ConfigVersionMS, 1)), ServerConfig: &pb.ServerConfig{EndpointHost: c.EndpointHost, SettingsJson: []byte(c.SettingsJSON), OutgoingIpv6: c.OutgoingIPv6}}})
		if err != nil {
			return "", err
		}
		return operations.ValidateSettingsResponse(response, id, p)
	})
}

func (s SettingsOperation) SettingsRecovery(ctx context.Context, p operations.SettingsUpdate, action string) (string, error) {
	return provisioning.RunVPNSettingsRecovery(ctx, s.Store, uninstall.Masque, p.NodeID, p.RecoveryID(), action)
}
func (s SettingsOperation) Publish(p operations.SettingsUpdate) (string, error) {
	c := *p.Masque
	current, err := s.Store.GetMasqueNodeConfig(p.NodeID)
	if err != nil {
		return "", err
	}
	if current.ConfigVersionMS == c.ConfigVersionMS {
		return "", nil
	}
	before, err := cfg.Decode([]byte(current.SettingsJSON))
	if err != nil {
		return "", err
	}
	after, err := cfg.Decode([]byte(c.SettingsJSON))
	if err != nil {
		return "", err
	}
	sources, err := s.Store.ListMasqueConfigSources(p.NodeID)
	if err != nil {
		return "", err
	}
	materials := make([]model.MasqueConnectionMaterial, 0, len(sources))

	for _, source := range sources {
		m := source.Material
		if before.AuthMode != after.AuthMode {
			m, err = settings.NewMaterial(c, m.ConnectionID, func() (string, error) { v, e := token.New(); return v.String(), e })
			if err != nil {
				return "", err
			}
		}
		materials = append(materials, m)
	}
	return "", s.Store.UpdateMasqueNodeConfig(c, p.PreviousMasque.ConfigVersionMS, materials, p.Network)
}

// ConfirmInstalled checks the actual agent ACK for the persisted desired revision.
func (s SettingsOperation) ConfirmInstalled(ctx context.Context, nodeID, operationID util.UUID) error {
	c, err := s.Store.GetMasqueNodeConfig(nodeID)
	if err != nil {
		return err
	}
	id := util.New()
	response, err := s.Hub.Request(ctx, nodeID, id, &pb.ServerMessage{Type: "edit_server_config", RequestId: protocol.ToProtoUUID(id), EditServerConfig: &pb.EditServerConfig{NodeId: protocol.ToProtoUUID(nodeID), Revision: uint64(c.ConfigVersionMS), ServerConfig: &pb.ServerConfig{EndpointHost: c.EndpointHost, SettingsJson: []byte(c.SettingsJSON), OutgoingIpv6: c.OutgoingIPv6}}})
	if err != nil {
		return err
	}
	reason, err := operations.ValidateSettingsResponse(response, id, operations.SettingsUpdate{NodeID: nodeID, OperationID: operationID, Masque: &c})
	if err != nil {
		return err
	}
	if reason != "" {
		return fmt.Errorf("%s", reason)
	}
	result := response.GetServerConfigApplyResult()
	if result.GetDesiredRevision() != uint64(c.ConfigVersionMS) || result.GetAppliedRevision() != uint64(c.ConfigVersionMS) {
		return fmt.Errorf("MASQUE agent acknowledged a different configuration revision")
	}
	return nil
}
