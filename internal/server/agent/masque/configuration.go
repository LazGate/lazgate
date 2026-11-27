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
	"laz/internal/server/common/model"
	"laz/internal/server/subscriptions"
	"time"
)

type SettingsStore interface {
	GetNode(util.UUID) (model.Node, error)
	GetMasqueNodeConfig(util.UUID) (model.MasqueNodeConfig, error)
	ListMasqueConfigSources(util.UUID) ([]model.MasqueConfigSource, error)
	UpdateMasqueNodeConfig(model.MasqueNodeConfig, int64, []model.MasqueConnectionMaterial, []model.IssuedConfig, *provisioning.NetworkSettings) error
}
type SettingsOperation struct {
	Store       SettingsStore
	Hub         *Hub
	Certificate func(context.Context, util.UUID, string) error
}

func (s SettingsOperation) Matches(p operations.SettingsUpdate) bool { return p.Masque != nil }
func (s SettingsOperation) PrepareNetwork(p *operations.SettingsUpdate, enabled bool) (string, error) {
	p.Masque.OutgoingIPv6 = enabled
	return "", nil
}
func (s SettingsOperation) Apply(ctx context.Context, id util.UUID, p operations.SettingsUpdate, rollback bool) (string, error) {
	c := p.Masque
	if rollback {
		c = p.PreviousMasque
	}
	if c == nil {
		return "В операции отсутствуют настройки VPN", nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if p.Resuming || p.PreviousMasque != nil && p.Masque.EndpointHost != p.PreviousMasque.EndpointHost {
		if err := s.Certificate(ctx, p.NodeID, c.EndpointHost); err != nil {
			return "", fmt.Errorf("Не удалось подготовить сертификат для публичного домена: %w", err)
		}
	}
	response, err := s.Hub.Request(ctx, p.NodeID, id, &pb.ServerMessage{Type: "edit_server_config", RequestId: protocol.ToProtoUUID(id), EditServerConfig: &pb.EditServerConfig{NodeId: protocol.ToProtoUUID(p.NodeID), Revision: uint64(max(c.ConfigVersionMS, 1)), ServerConfig: &pb.ServerConfig{EndpointHost: c.EndpointHost, SettingsJson: []byte(c.SettingsJSON), OutgoingIpv6: c.OutgoingIPv6}}})
	if err != nil {
		return "", err
	}
	return operations.ValidateSettingsResponse(response, id, p)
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
	node, err := s.Store.GetNode(p.NodeID)
	if err != nil {
		return "", err
	}
	materials := make([]model.MasqueConnectionMaterial, 0, len(sources))
	configs := []model.IssuedConfig{}
	for _, source := range sources {
		m := source.Material
		if before.AuthMode != after.AuthMode {
			m, err = settings.NewMaterial(c, m.ConnectionID, func() (string, error) { v, e := token.New(); return v.String(), e })
			if err != nil {
				return "", err
			}
		}
		issued, e := subscriptions.Masque(c, m, subscriptions.ConfigName(node, source.Name))
		if e != nil {
			return "", e
		}
		if len(issued) == 0 {
			return "Выбранные параметры не поддерживаются клиентскими профилями", nil
		}
		materials = append(materials, m)
		configs = append(configs, issued...)
	}
	return "", s.Store.UpdateMasqueNodeConfig(c, p.PreviousMasque.ConfigVersionMS, materials, configs, p.Network)
}
