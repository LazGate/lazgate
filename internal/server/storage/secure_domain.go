package store

import (
	"context"

	digest "laz/internal/common/digest"
	masqueprotocol "laz/internal/common/protocol/masque"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
)

func (s *SecureStore) CreateUser(v model.User) (model.User, error) {
	return s.inner.CreateUser(v)
}

func (s *SecureStore) CreateUserWithPolicies(v model.User, ids []util.UUID) (model.User, error) {
	return s.inner.CreateUserWithPolicies(v, ids)
}
func (s *SecureStore) SetUserPolicies(id util.UUID, ids []util.UUID) error {
	return s.inner.SetUserPolicies(id, ids)
}

func (s *SecureStore) GetUser(id util.UUID) (model.User, error) {
	return s.inner.GetUser(id)
}
func (s *SecureStore) ListUsers() []model.User { return s.inner.ListUsers() }
func (s *SecureStore) UpdateUserStatus(id util.UUID, status model.UserStatus) (model.User, error) {
	return s.inner.UpdateUserStatus(id, status)
}

func (s *SecureStore) CreateNode(v model.Node) (model.Node, error) { return s.inner.CreateNode(v) }
func (s *SecureStore) ListNodes() []model.Node                     { return s.inner.ListNodes() }
func (s *SecureStore) GetNode(id util.UUID) (model.Node, error) {
	return s.inner.GetNode(id)
}
func (s *SecureStore) SoftDeleteNode(id util.UUID) (model.Node, error) {
	return s.inner.SoftDeleteNode(id)
}

func (s *SecureStore) CreateNodeInstance(v model.NodeInstance) (model.NodeInstance, error) {
	if cryptoErr := s.encrypt(&v.SSHKey); cryptoErr != nil {
		return model.NodeInstance{}, cryptoErr
	}

	created, err := s.inner.CreateNodeInstance(v)
	if cryptoErr := s.decrypt(&created.SSHKey); cryptoErr != nil {
		return model.NodeInstance{}, cryptoErr
	}

	return created, err
}

func (s *SecureStore) CreateNodeWithInstanceAndAgentInstallation(node model.Node, instance model.NodeInstance, installation model.AgentInstallation) (model.Node, model.NodeInstance, model.AgentInstallation, error) {
	if cryptoErr := s.encrypt(&instance.SSHKey); cryptoErr != nil {
		return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, cryptoErr
	}

	node, instance, installation, err := s.inner.CreateNodeWithInstanceAndAgentInstallation(node, instance, installation)
	if cryptoErr := s.decrypt(&instance.SSHKey); cryptoErr != nil {
		return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, cryptoErr
	}

	return node, instance, installation, err
}

func (s *SecureStore) GetNodeInstance(id util.UUID) (model.NodeInstance, error) {
	v, err := s.inner.GetNodeInstance(id)
	if cryptoErr := s.decrypt(&v.SSHKey); cryptoErr != nil {
		return model.NodeInstance{}, cryptoErr
	}

	return v, err
}

func (s *SecureStore) GetActiveNodeInstance(nodeID util.UUID) (model.NodeInstance, error) {
	v, err := s.inner.GetActiveNodeInstance(nodeID)
	if cryptoErr := s.decrypt(&v.SSHKey); cryptoErr != nil {
		return model.NodeInstance{}, cryptoErr
	}

	return v, err
}

func (s *SecureStore) ListNodeInstances() ([]model.NodeInstance, error) {
	items, err := s.inner.ListNodeInstances()
	if err != nil {
		return nil, err
	}
	for i := range items {
		if cryptoErr := s.decrypt(&items[i].SSHKey); cryptoErr != nil {
			return nil, cryptoErr
		}
	}
	return items, nil
}

func (s *SecureStore) CreateAgentInstallation(v model.AgentInstallation) (model.AgentInstallation, error) {
	return s.inner.CreateAgentInstallation(v)
}

func (s *SecureStore) GetAgentInstallation(id util.UUID) (model.AgentInstallation, error) {
	return s.inner.GetAgentInstallation(id)
}

func (s *SecureStore) ListAgentInstallations() []model.AgentInstallation {
	return s.inner.ListAgentInstallations()
}

func (s *SecureStore) GetActiveAgentInstallationByCertificateFingerprint(fingerprint digest.SHA256) (model.AgentInstallation, error) {
	return s.inner.GetActiveAgentInstallationByCertificateFingerprint(fingerprint)
}

func (s *SecureStore) LookupActiveAgentInstallation(fingerprint digest.SHA256) (agentprotocol.InstallationRecord, error) {
	return s.inner.LookupActiveAgentInstallation(fingerprint)
}

func (s *SecureStore) CreateConnectionBundle(v model.ConnectionBundle) (model.ConnectionBundle, error) {
	if v.MasqueMaterial != nil {
		material := *v.MasqueMaterial
		for _, field := range []*string{&material.Password, &material.CertificatePEM, &material.PrivateKeyPEM} {
			if err := s.encrypt(field); err != nil {
				return model.ConnectionBundle{}, err
			}
		}
		v.MasqueMaterial = &material
	}
	if v.Hysteria2Material != nil {
		material := *v.Hysteria2Material
		if cryptoErr := s.encrypt(&material.Password); cryptoErr != nil {
			return model.ConnectionBundle{}, cryptoErr
		}

		v.Hysteria2Material = &material
	}
	if v.AmneziaWGMaterial != nil {
		material := *v.AmneziaWGMaterial
		if cryptoErr := s.encrypt(&material.ClientPrivateKey); cryptoErr != nil {
			return model.ConnectionBundle{}, cryptoErr
		}
		if cryptoErr := s.encrypt(&material.PresharedKey); cryptoErr != nil {
			return model.ConnectionBundle{}, cryptoErr
		}

		v.AmneziaWGMaterial = &material
	}
	for i := range v.Configs {
		if cryptoErr := s.encryptConfig(&v.Configs[i]); cryptoErr != nil {
			return model.ConnectionBundle{}, cryptoErr
		}

	}
	created, err := s.inner.CreateConnectionBundle(v)
	if created.MasqueMaterial != nil {
		for _, field := range []*string{&created.MasqueMaterial.Password, &created.MasqueMaterial.CertificatePEM, &created.MasqueMaterial.PrivateKeyPEM} {
			if err := s.decrypt(field); err != nil {
				return model.ConnectionBundle{}, err
			}
		}
	}
	if created.Hysteria2Material != nil {
		if cryptoErr := s.decrypt(&created.Hysteria2Material.Password); cryptoErr != nil {
			return model.ConnectionBundle{}, cryptoErr
		}

	}
	if created.AmneziaWGMaterial != nil {
		if cryptoErr := s.decrypt(&created.AmneziaWGMaterial.ClientPrivateKey); cryptoErr != nil {
			return model.ConnectionBundle{}, cryptoErr
		}
		if cryptoErr := s.decrypt(&created.AmneziaWGMaterial.PresharedKey); cryptoErr != nil {
			return model.ConnectionBundle{}, cryptoErr
		}

	}
	for i := range created.Configs {
		if cryptoErr := s.decryptConfig(&created.Configs[i]); cryptoErr != nil {
			return model.ConnectionBundle{}, cryptoErr
		}

	}
	return created, err
}
func (s *SecureStore) GetConnection(id util.UUID) (model.Connection, error) {
	return s.inner.GetConnection(id)
}
func (s *SecureStore) UpdateConnectionDesiredStatus(id util.UUID, status model.ConnectionStatus) (model.Connection, error) {
	return s.inner.UpdateConnectionDesiredStatus(id, status)
}
func (s *SecureStore) FinalizeConnectionsForAuthSnapshot(nodeID util.UUID, userID util.UUID, version int64) ([]model.Connection, error) {
	return s.inner.FinalizeConnectionsForAuthSnapshot(nodeID, userID, version)
}
func (s *SecureStore) ListConnections() []model.Connection { return s.inner.ListConnections() }
func (s *SecureStore) CountActiveConnectionsForUser(userID util.UUID) (int, error) {
	return s.inner.CountActiveConnectionsForUser(userID)
}

func (s *SecureStore) CreateHysteria2NodeConfig(v model.Hysteria2NodeConfig) (model.Hysteria2NodeConfig, error) {
	if cryptoErr := s.encrypt(&v.SettingsJSON); cryptoErr != nil {
		return model.Hysteria2NodeConfig{}, cryptoErr
	}
	if cryptoErr := s.encrypt(&v.ObfsPassword); cryptoErr != nil {
		return model.Hysteria2NodeConfig{}, cryptoErr
	}

	v, err := s.inner.CreateHysteria2NodeConfig(v)
	if cryptoErr := s.decrypt(&v.ObfsPassword); cryptoErr != nil {
		return model.Hysteria2NodeConfig{}, cryptoErr
	}
	if cryptoErr := s.decrypt(&v.SettingsJSON); cryptoErr != nil {
		return model.Hysteria2NodeConfig{}, cryptoErr
	}

	return v, err
}
func (s *SecureStore) GetHysteria2NodeConfig(nodeID util.UUID) (model.Hysteria2NodeConfig, error) {
	v, err := s.inner.GetHysteria2NodeConfig(nodeID)
	if cryptoErr := s.decrypt(&v.ObfsPassword); cryptoErr != nil {
		return model.Hysteria2NodeConfig{}, cryptoErr
	}
	if cryptoErr := s.decrypt(&v.SettingsJSON); cryptoErr != nil {
		return model.Hysteria2NodeConfig{}, cryptoErr
	}

	return v, err
}

func (s *SecureStore) UpdateHysteria2NodeConfig(v model.Hysteria2NodeConfig, expected int64, configs []model.IssuedConfig, network *provisioning.NetworkSettings) error {
	if cryptoErr := s.encrypt(&v.SettingsJSON); cryptoErr != nil {
		return cryptoErr
	}
	if cryptoErr := s.encrypt(&v.ObfsPassword); cryptoErr != nil {
		return cryptoErr
	}
	encrypted := make([]model.IssuedConfig, len(configs))
	for i, c := range configs {
		encrypted[i] = c
		if cryptoErr := s.encryptConfig(&encrypted[i]); cryptoErr != nil {
			return cryptoErr
		}
	}
	return s.inner.UpdateHysteria2NodeConfig(v, expected, encrypted, network)
}
func (s *SecureStore) SetHysteria2ConfigResult(id util.UUID, version int64, errorID util.UUID) error {
	return s.inner.SetHysteria2ConfigResult(id, version, errorID)
}
func (s *SecureStore) GetHysteria2ConnectionMaterial(connectionID util.UUID) (model.Hysteria2ConnectionMaterial, error) {
	v, err := s.inner.GetHysteria2ConnectionMaterial(connectionID)
	if cryptoErr := s.decrypt(&v.Password); cryptoErr != nil {
		return model.Hysteria2ConnectionMaterial{}, cryptoErr
	}

	return v, err
}

func (s *SecureStore) ListHysteria2ConfigSources(id util.UUID) ([]model.Hysteria2ConfigSource, error) {
	items, err := s.inner.ListHysteria2ConfigSources(id)
	for i := range items {
		if cryptoErr := s.decrypt(&items[i].Password); cryptoErr != nil {
			return nil, cryptoErr
		}
	}
	return items, err
}
func (s *SecureStore) ListHysteriaSyncConnections(ctx context.Context, nodeID util.UUID, query agentprotocol.Query) ([]agentprotocol.StoredConnection[string], error) {
	return s.inner.ListHysteriaSyncConnections(ctx, nodeID, query)
}

func (s *SecureStore) ListMasqueSyncConnections(ctx context.Context, nodeID util.UUID, query agentprotocol.Query) ([]agentprotocol.StoredConnection[masqueprotocol.Credential], error) {
	return s.inner.ListMasqueSyncConnections(ctx, nodeID, query)
}

func (s *SecureStore) CreateIssuedConfig(v model.IssuedConfig) (model.IssuedConfig, error) {
	if cryptoErr := s.encryptConfig(&v); cryptoErr != nil {
		return model.IssuedConfig{}, cryptoErr
	}

	v, err := s.inner.CreateIssuedConfig(v)
	if cryptoErr := s.decryptConfig(&v); cryptoErr != nil {
		return model.IssuedConfig{}, cryptoErr
	}

	return v, err
}
func (s *SecureStore) ListIssuedConfigs() ([]model.IssuedConfig, error) {
	items, err := s.inner.ListIssuedConfigs()
	if err != nil {
		return nil, err
	}
	for i := range items {
		if cryptoErr := s.decryptConfig(&items[i]); cryptoErr != nil {
			return nil, cryptoErr
		}
	}
	return items, nil
}
func (s *SecureStore) CreateConfigProfile(v model.ConfigProfile) (model.ConfigProfile, error) {
	return s.inner.CreateConfigProfile(v)
}
func (s *SecureStore) ListConfigProfiles() []model.ConfigProfile {
	return s.inner.ListConfigProfiles()
}

func (s *SecureStore) CreateNativeAmneziaWGNode(node model.Node, config model.AmneziaWGNodeConfig) (model.Node, model.AmneziaWGNodeConfig, error) {
	if cryptoErr := s.encrypt(&config.HeaderProtectionKey); cryptoErr != nil {
		return model.Node{}, model.AmneziaWGNodeConfig{}, cryptoErr
	}
	if cryptoErr := s.encrypt(&config.ServerPrivateKey); cryptoErr != nil {
		return model.Node{}, model.AmneziaWGNodeConfig{}, cryptoErr
	}

	node, config, err := s.inner.CreateNativeAmneziaWGNode(node, config)
	if cryptoErr := s.decrypt(&config.HeaderProtectionKey); cryptoErr != nil {
		return model.Node{}, model.AmneziaWGNodeConfig{}, cryptoErr
	}
	if cryptoErr := s.decrypt(&config.ServerPrivateKey); cryptoErr != nil {
		return model.Node{}, model.AmneziaWGNodeConfig{}, cryptoErr
	}

	return node, config, err
}
func (s *SecureStore) CreateAmneziaWGNodeConfig(v model.AmneziaWGNodeConfig) (model.AmneziaWGNodeConfig, error) {
	if cryptoErr := s.encrypt(&v.HeaderProtectionKey); cryptoErr != nil {
		return model.AmneziaWGNodeConfig{}, cryptoErr
	}
	if cryptoErr := s.encrypt(&v.ServerPrivateKey); cryptoErr != nil {
		return model.AmneziaWGNodeConfig{}, cryptoErr
	}

	v, err := s.inner.CreateAmneziaWGNodeConfig(v)
	if cryptoErr := s.decrypt(&v.HeaderProtectionKey); cryptoErr != nil {
		return model.AmneziaWGNodeConfig{}, cryptoErr
	}
	if cryptoErr := s.decrypt(&v.ServerPrivateKey); cryptoErr != nil {
		return model.AmneziaWGNodeConfig{}, cryptoErr
	}

	return v, err
}
func (s *SecureStore) GetAmneziaWGNodeConfig(nodeID util.UUID) (model.AmneziaWGNodeConfig, error) {
	v, err := s.inner.GetAmneziaWGNodeConfig(nodeID)
	if cryptoErr := s.decrypt(&v.HeaderProtectionKey); cryptoErr != nil {
		return model.AmneziaWGNodeConfig{}, cryptoErr
	}
	if cryptoErr := s.decrypt(&v.ServerPrivateKey); cryptoErr != nil {
		return model.AmneziaWGNodeConfig{}, cryptoErr
	}

	return v, err
}

func (s *SecureStore) UpdateAmneziaWGNodeConfig(v model.AmneziaWGNodeConfig, expected int64, configs []model.IssuedConfig, network *provisioning.NetworkSettings) error {
	if cryptoErr := s.encrypt(&v.HeaderProtectionKey); cryptoErr != nil {
		return cryptoErr
	}
	if cryptoErr := s.encrypt(&v.ServerPrivateKey); cryptoErr != nil {
		return cryptoErr
	}
	items := append([]model.IssuedConfig(nil), configs...)
	for i := range items {
		if cryptoErr := s.encrypt(&items[i].Config); cryptoErr != nil {
			return cryptoErr
		}
	}
	return s.inner.UpdateAmneziaWGNodeConfig(v, expected, items, network)
}

func (s *SecureStore) SetAmneziaWGConfigResult(nodeID util.UUID, version int64, errorID util.UUID) error {
	return s.inner.SetAmneziaWGConfigResult(nodeID, version, errorID)
}
func (s *SecureStore) GetAmneziaWGConnectionMaterial(connectionID util.UUID) (model.AmneziaWGConnectionMaterial, error) {
	v, err := s.inner.GetAmneziaWGConnectionMaterial(connectionID)
	if cryptoErr := s.decrypt(&v.ClientPrivateKey); cryptoErr != nil {
		return model.AmneziaWGConnectionMaterial{}, cryptoErr
	}
	if cryptoErr := s.decrypt(&v.PresharedKey); cryptoErr != nil {
		return model.AmneziaWGConnectionMaterial{}, cryptoErr
	}

	return v, err
}
func (s *SecureStore) ListAmneziaWGConnectionMaterials(nodeID util.UUID) ([]model.AmneziaWGConnectionMaterial, error) {
	items, err := s.inner.ListAmneziaWGConnectionMaterials(nodeID)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if cryptoErr := s.decrypt(&items[i].ClientPrivateKey); cryptoErr != nil {
			return nil, cryptoErr
		}
		if cryptoErr := s.decrypt(&items[i].PresharedKey); cryptoErr != nil {
			return nil, cryptoErr
		}
	}
	return items, nil
}
func (s *SecureStore) ListAmneziaWGSyncConnections(ctx context.Context, nodeID util.UUID, query agentprotocol.Query) ([]agentprotocol.StoredConnection[model.AmneziaWGSyncMaterial], error) {
	items, err := s.inner.ListAmneziaWGSyncConnections(ctx, nodeID, query)
	for i := range items {
		if !items[i].Active {
			continue
		}
		if cryptoErr := s.decrypt(&items[i].Material.PresharedKey); cryptoErr != nil {
			return nil, cryptoErr
		}
	}
	return items, err
}

func (s *SecureStore) CreateUserPortalToken(v model.UserPortalToken) (model.UserPortalToken, error) {
	return s.inner.CreateUserPortalToken(v)
}
func (s *SecureStore) ListUserPortalTokens() ([]model.UserPortalToken, error) {
	return s.inner.ListUserPortalTokens()
}
func (s *SecureStore) GetUserPortalTokenByHash(hash digest.SHA256) (model.UserPortalToken, error) {
	return s.inner.GetUserPortalTokenByHash(hash)
}
func (s *SecureStore) TouchUserPortalToken(id util.UUID) error {
	return s.inner.TouchUserPortalToken(id)
}
func (s *SecureStore) CreateConnectionSubscriptionToken(v model.ConnectionSubscriptionToken) (model.ConnectionSubscriptionToken, error) {
	return s.inner.CreateConnectionSubscriptionToken(v)
}
func (s *SecureStore) ListConnectionSubscriptionTokens() ([]model.ConnectionSubscriptionToken, error) {
	return s.inner.ListConnectionSubscriptionTokens()
}
func (s *SecureStore) GetConnectionSubscriptionTokenByHash(hash digest.SHA256) (model.ConnectionSubscriptionToken, error) {
	return s.inner.GetConnectionSubscriptionTokenByHash(hash)
}
func (s *SecureStore) TouchConnectionSubscriptionToken(id util.UUID) error {
	return s.inner.TouchConnectionSubscriptionToken(id)
}

func (s *SecureStore) UpsertNodeRuntime(v model.NodeRuntime) error {
	return s.inner.UpsertNodeRuntime(v)
}
func (s *SecureStore) GetNodeRuntime(id util.UUID) (model.NodeRuntime, error) {
	return s.inner.GetNodeRuntime(id)
}
func (s *SecureStore) ListNodeRuntimes() []model.NodeRuntime { return s.inner.ListNodeRuntimes() }
func (s *SecureStore) ListNodeRuntimesChecked() ([]model.NodeRuntime, error) {
	return s.inner.ListNodeRuntimesChecked()
}
func (s *SecureStore) UpsertNodeOnlineConnections(id util.UUID, items []model.NodeOnlineConnection) error {
	return s.inner.UpsertNodeOnlineConnections(id, items)
}
func (s *SecureStore) ListNodeOnlineConnections(id util.UUID) []model.NodeOnlineConnection {
	return s.inner.ListNodeOnlineConnections(id)
}
func (s *SecureStore) ListAllNodeOnlineConnections() []model.NodeOnlineConnection {
	return s.inner.ListAllNodeOnlineConnections()
}
func (s *SecureStore) ApplyUsageRecords(requestID util.UUID, nodeInstanceID util.UUID, records []model.UsageRecord) ([]model.ConnectionUsageTotal, bool, error) {
	return s.inner.ApplyUsageRecords(requestID, nodeInstanceID, records)
}
func (s *SecureStore) ListUsageRecords() []model.UsageRecord { return s.inner.ListUsageRecords() }
func (s *SecureStore) NodeUsageSummary(instanceID util.UUID, fromMS int64, toMS int64, section string) (model.NodeUsageSummary, error) {
	return s.inner.NodeUsageSummary(instanceID, fromMS, toMS, section)
}

func (s *SecureStore) UserTelemetry(userID util.UUID, fromMS int64, toMS int64, hourly bool) (model.UserTelemetry, error) {
	return s.inner.UserTelemetry(userID, fromMS, toMS, hourly)
}

func (s *SecureStore) UserTrafficTotals(fromMS int64, toMS int64) (map[util.UUID]model.UserTrafficTotals, error) {
	return s.inner.UserTrafficTotals(fromMS, toMS)
}
func (s *SecureStore) ListUsageRecordsRange(fromMS int64, toMS int64, limit int) []model.UsageRecord {
	return s.inner.ListUsageRecordsRange(fromMS, toMS, limit)
}
func (s *SecureStore) ListNodeStatusIntervals(fromMS int64, toMS int64) []model.NodeStatusInterval {
	return s.inner.ListNodeStatusIntervals(fromMS, toMS)
}

func (s *SecureStore) ListInstanceStatusIntervals(instanceID util.UUID, fromMS int64, toMS int64) ([]model.NodeStatusInterval, error) {
	return s.inner.ListInstanceStatusIntervals(instanceID, fromMS, toMS)
}

func (s *SecureStore) Summary(userID util.UUID) (model.UserSummary, error) {
	summary, err := s.inner.Summary(userID)
	for i := range summary.Configs {
		if cryptoErr := s.decryptConfig(&summary.Configs[i]); cryptoErr != nil {
			return model.UserSummary{}, cryptoErr
		}

	}
	return summary, err
}

func (s *SecureStore) DisableAgentInstallation(id util.UUID) error {
	return s.inner.DisableAgentInstallation(id)
}
