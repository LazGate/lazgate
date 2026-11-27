package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"laz/internal/server/common/storageerrors"
	"strings"

	digest "laz/internal/common/digest"

	masqueprotocol "laz/internal/common/protocol/masque"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"

	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
	"laz/internal/server/storage/record"
)

func defaultNode(v model.Node) model.Node {
	t := now()
	if v.ID.IsZero() {
		v.ID = NewID("nod")
	}
	if v.Status == "" {
		v.Status = model.StatusActive
	}
	v.CreatedAt = t
	v.UpdatedAt = t
	return v
}

func (s *SQLStore) CreateNode(v model.Node) (model.Node, error) {
	v = defaultNode(v)
	_, err := s.exec(`insert into nodes(id, name, type, region, status, created_at, updated_at) values(?, ?, ?, ?, ?, ?, ?)`,
		v.ID, v.Name, v.Type, v.Region, v.Status, ts(v.CreatedAt), ts(v.UpdatedAt))
	return v, err
}

func (s *SQLStore) ListNodes() []model.Node {
	rows, err := s.query(`select id, name, type, region, status, created_at, updated_at from nodes order by name, id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []model.Node
	for rows.Next() {
		v, err := scanNode(rows)
		if err == nil {
			out = append(out, v)
		}
	}
	return out
}

func (s *SQLStore) GetNode(id util.UUID) (model.Node, error) {
	return scanNode(s.queryRow(`select id, name, type, region, status, created_at, updated_at from nodes where id = ?`, id))
}

func (s *SQLStore) SoftDeleteNode(id util.UUID) (model.Node, error) {
	ids, err := s.activeInstallationIDs(id)
	if err != nil {
		return model.Node{}, err
	}
	err = s.installationStreams.Disable(ids, func() error {
		t := now()
		version := t.UnixMilli()
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.Exec(s.rebind(`update connections set desired_status = ?, desired_version_ms = case when desired_version_ms >= ? then desired_version_ms + 1 else ? end, updated_at = ? where node_id = ? and desired_status != ?`), s.sqlArgs(model.StatusDeleted, version, version, ts(t), id, model.StatusDeleted)...); err != nil {
			return err
		}
		if err = s.disableInstallationRecords(tx, ids); err != nil {
			return err
		}

		if _, err = tx.Exec(s.rebind(`update node_instances set status = ?, retired_at = ?, updated_at = ? where node_id = ? and status = ?`), s.sqlArgs(model.StatusDeleted, ts(t), ts(t), id, model.StatusActive)...); err != nil {
			return err
		}
		if _, err = tx.Exec(s.rebind(`update nodes set status = ?, updated_at = ? where id = ?`), s.sqlArgs(model.StatusDeleted, ts(t), id)...); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return model.Node{}, err
	}
	return s.GetNode(id)
}

func defaultNodeInstance(v model.NodeInstance) model.NodeInstance {
	t := now()
	if v.ID.IsZero() {
		v.ID = NewID("nins")
	}
	if v.SSHPort == 0 {
		v.SSHPort = 22
	}
	if v.Status == "" {
		v.Status = model.StatusActive
	}
	if v.ActivatedAt.IsZero() && v.Status == model.StatusActive {
		v.ActivatedAt = t
	}
	v.CreatedAt = t
	v.UpdatedAt = t
	return v
}

func (s *SQLStore) CreateNodeInstance(v model.NodeInstance) (model.NodeInstance, error) {
	if _, err := s.GetNode(v.NodeID); err != nil {
		return model.NodeInstance{}, err
	}
	v = defaultNodeInstance(v)
	_, err := s.exec(`insert into node_instances(id, node_id, host, ssh_port, ssh_user, ssh_key, status, created_at, updated_at, activated_at, retired_at) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.ID, v.NodeID, v.Host, v.SSHPort, v.SSHUser, v.SSHKey, v.Status, ts(v.CreatedAt), ts(v.UpdatedAt), tsOrNil(v.ActivatedAt), tsOrNil(v.RetiredAt))
	return v, err
}

func (s *SQLStore) GetNodeInstance(id util.UUID) (model.NodeInstance, error) {
	return scanNodeInstance(s.queryRow(nodeInstanceSelect+` where id = ?`, id))
}

func (s *SQLStore) GetActiveNodeInstance(nodeID util.UUID) (model.NodeInstance, error) {
	return scanNodeInstance(s.queryRow(nodeInstanceSelect+` where node_id = ? and status = ? order by activated_at desc, created_at desc limit 1`, nodeID, model.StatusActive))
}

func (s *SQLStore) ListNodeInstances() ([]model.NodeInstance, error) {
	rows, err := s.query(nodeInstanceSelect + ` order by created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.NodeInstance
	for rows.Next() {
		v, err := scanNodeInstance(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

const nodeInstanceSelect = `select id, node_id, host, ssh_port, ssh_user, ssh_key, status, created_at, updated_at, activated_at, retired_at from node_instances`

func defaultAgentInstallation(v model.AgentInstallation, instanceID util.UUID) model.AgentInstallation {
	t := now()
	if v.ID.IsZero() {
		v.ID = NewID("ain")
	}
	v.NodeInstanceID = instanceID
	v.AgentType = strings.TrimSpace(v.AgentType)
	if v.Status == "" {
		v.Status = model.StatusActive
	}
	v.CreatedAt = t
	v.UpdatedAt = t
	return v
}

func validateAgentInstallation(v model.AgentInstallation) error {
	if v.NodeInstanceID.IsZero() || v.AgentType == "" || v.CertificateFingerprintSHA256.IsZero() {
		return errors.New("agent installation instance, type and certificate fingerprint are required")
	}
	return nil
}

func (s *SQLStore) CreateAgentInstallation(v model.AgentInstallation) (model.AgentInstallation, error) {
	if _, err := s.GetNodeInstance(v.NodeInstanceID); err != nil {
		return model.AgentInstallation{}, err
	}
	v = defaultAgentInstallation(v, v.NodeInstanceID)
	if err := validateAgentInstallation(v); err != nil {
		return model.AgentInstallation{}, err
	}
	persist := func() error {
		_, err := s.exec(`insert into agent_installations(id, node_instance_id, agent_type, status, certificate_fingerprint_sha256, certificate_serial, certificate_not_before, certificate_not_after, created_at, updated_at) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			v.ID, v.NodeInstanceID, v.AgentType, v.Status, v.CertificateFingerprintSHA256, v.CertificateSerial, tsOrNil(v.CertificateNotBefore), tsOrNil(v.CertificateNotAfter), ts(v.CreatedAt), ts(v.UpdatedAt))
		return err
	}
	var err error
	if v.Status == model.StatusActive {
		err = s.installationStreams.Activate(v.ID, persist)
	} else {
		err = persist()
	}

	return v, err
}

func (s *SQLStore) GetActiveAgentInstallationByCertificateFingerprint(fingerprint digest.SHA256) (model.AgentInstallation, error) {
	return scanAgentInstallation(s.queryRow(agentInstallationSelect+` where certificate_fingerprint_sha256 = ? and status = ?`, fingerprint, model.StatusActive))
}

func (s *SQLStore) LookupActiveAgentInstallation(fingerprint digest.SHA256) (agentprotocol.InstallationRecord, error) {
	var record agentprotocol.InstallationRecord
	err := s.queryRow(`select ai.id, ni.node_id, ai.agent_type
		from agent_installations ai
		join node_instances ni on ni.id = ai.node_instance_id
		where ai.certificate_fingerprint_sha256 = ? and ai.status = ?`,
		fingerprint, model.StatusActive,
	).Scan(&record.ID, &record.NodeID, &record.AgentType)
	if err == nil {
		record.Streams = s.installationStreams.Lookup(record.ID)
		if record.Streams == nil {
			return agentprotocol.InstallationRecord{}, storageerrors.ErrNotFound
		}
	}
	return record, err
}

func (s *SQLStore) GetAgentInstallation(id util.UUID) (model.AgentInstallation, error) {
	return scanAgentInstallation(s.queryRow(agentInstallationSelect+` where id = ?`, id))
}

func (s *SQLStore) ListAgentInstallations() []model.AgentInstallation {
	rows, err := s.query(agentInstallationSelect + ` order by created_at, id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []model.AgentInstallation
	for rows.Next() {
		v, err := scanAgentInstallation(rows)
		if err == nil {
			out = append(out, v)
		}
	}
	return out
}

const agentInstallationSelect = `select id, node_instance_id, agent_type, status, certificate_fingerprint_sha256, certificate_serial, certificate_not_before, certificate_not_after, created_at, updated_at from agent_installations`

func (s *SQLStore) CreateNodeWithInstanceAndAgentInstallation(node model.Node, instance model.NodeInstance, installation model.AgentInstallation) (model.Node, model.NodeInstance, model.AgentInstallation, error) {
	node = defaultNode(node)
	instance.NodeID = node.ID
	instance = defaultNodeInstance(instance)
	installation = defaultAgentInstallation(installation, instance.ID)
	if err := validateAgentInstallation(installation); err != nil {
		return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, err
	}
	persist := func() error {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if _, err = tx.Exec(s.rebind(`insert into nodes(id, name, type, region, status, created_at, updated_at) values(?, ?, ?, ?, ?, ?, ?)`), s.sqlArgs(node.ID, node.Name, node.Type, node.Region, node.Status, ts(node.CreatedAt), ts(node.UpdatedAt))...); err != nil {
			return err
		}
		if _, err = tx.Exec(s.rebind(`insert into node_instances(id, node_id, host, ssh_port, ssh_user, ssh_key, status, created_at, updated_at, activated_at, retired_at) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), s.sqlArgs(instance.ID, instance.NodeID, instance.Host, instance.SSHPort, instance.SSHUser, instance.SSHKey, instance.Status, ts(instance.CreatedAt), ts(instance.UpdatedAt), tsOrNil(instance.ActivatedAt), tsOrNil(instance.RetiredAt))...); err != nil {
			return err
		}
		if _, err = tx.Exec(s.rebind(`insert into agent_installations(id, node_instance_id, agent_type, status, certificate_fingerprint_sha256, certificate_serial, certificate_not_before, certificate_not_after, created_at, updated_at) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), s.sqlArgs(installation.ID, installation.NodeInstanceID, installation.AgentType, installation.Status, installation.CertificateFingerprintSHA256, installation.CertificateSerial, tsOrNil(installation.CertificateNotBefore), tsOrNil(installation.CertificateNotAfter), ts(installation.CreatedAt), ts(installation.UpdatedAt))...); err != nil {
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
		return nil
	}
	var err error
	if installation.Status == model.StatusActive {
		err = s.installationStreams.Activate(installation.ID, persist)
	} else {
		err = persist()
	}
	if err != nil {
		return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, err
	}

	return node, instance, installation, nil
}

func (s *SQLStore) CreateConnectionBundle(bundle model.ConnectionBundle) (model.ConnectionBundle, error) {
	v := bundle.Connection
	if _, err := s.GetUser(v.UserID); err != nil {
		return model.ConnectionBundle{}, err
	}
	node, err := s.GetNode(v.NodeID)
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	if err = validateConnectionBundle(node, bundle); err != nil {
		return model.ConnectionBundle{}, err
	}
	t := now()
	if v.ID.IsZero() {
		v.ID = NewID("con")
	}
	if strings.TrimSpace(v.Name) == "" {
		return model.ConnectionBundle{}, errors.New("connection name is required")
	}
	if v.DesiredStatus == "" {
		v.DesiredStatus = model.ConnectionStatusActive
	}
	if v.AppliedStatus == "" {
		v.AppliedStatus = model.ConnectionStatusAbsent
	}
	if v.DesiredVersionMS == 0 {
		v.DesiredVersionMS = t.UnixMilli()
	}
	v.CreatedAt, v.UpdatedAt = t, t
	tx, err := s.db.Begin()
	if err != nil {
		return model.ConnectionBundle{}, err
	}
	defer tx.Rollback()
	// Lock configuration before connections, matching the settings update order.
	if (bundle.AmneziaWGMaterial != nil || bundle.MasqueMaterial != nil) && bundle.ExpectedNodeConfigVersionMS > 0 {
		table := "amneziawg_node_configs"
		if bundle.MasqueMaterial != nil {
			table = "masque_node_configs"
		}
		result, err := tx.Exec(s.rebind(`update `+table+` set config_version_ms = config_version_ms where node_id = ? and config_version_ms = ?`), s.sqlArgs(v.NodeID, bundle.ExpectedNodeConfigVersionMS)...)
		if err != nil {
			return model.ConnectionBundle{}, err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return model.ConnectionBundle{}, err
		}
		if n != 1 {
			return model.ConnectionBundle{}, storageerrors.ErrConflict
		}
	}
	if _, err = tx.Exec(s.rebind(`insert into connections(id, user_id, node_id, name, protocol, desired_status, applied_status, desired_version_ms, applied_version_ms, last_error_id, created_at, updated_at) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), s.sqlArgs(v.ID, v.UserID, v.NodeID, v.Name, v.Protocol, v.DesiredStatus, v.AppliedStatus, v.DesiredVersionMS, v.AppliedVersionMS, v.LastErrorID, ts(t), ts(t))...); err != nil {
		if isUniqueConstraintError(err) {
			return model.ConnectionBundle{}, storageerrors.ErrDuplicateConnection
		}
		return model.ConnectionBundle{}, err
	}
	bundle.Connection = v
	if bundle.MasqueMaterial != nil {
		material := *bundle.MasqueMaterial
		material.ConnectionID = v.ID
		material.CreatedAt, material.UpdatedAt = t, t
		if _, err = tx.Exec(s.rebind(`insert into masque_connection_materials(connection_id, password_encrypted, password_hash, public_key_spki, certificate_encrypted,private_key_encrypted,created_at, updated_at) values(?, ?, ?, ?, ?, ?, ?, ?)`), s.sqlArgs(material.ConnectionID, material.Password, material.PasswordHash, base64.StdEncoding.EncodeToString(material.PublicKeySPKI), material.CertificatePEM, material.PrivateKeyPEM, ts(t), ts(t))...); err != nil {
			return model.ConnectionBundle{}, err
		}
		bundle.MasqueMaterial = &material
	}
	if bundle.Hysteria2Material != nil {
		material := *bundle.Hysteria2Material
		material.ConnectionID = v.ID
		material.CreatedAt, material.UpdatedAt = t, t
		if _, err = tx.Exec(s.rebind(`insert into hysteria2_connection_materials(connection_id, password_encrypted, password_hash, created_at, updated_at) values(?, ?, ?, ?, ?)`), s.sqlArgs(material.ConnectionID, material.Password, material.PasswordHash, ts(t), ts(t))...); err != nil {
			return model.ConnectionBundle{}, err
		}
		bundle.Hysteria2Material = &material
	}
	if bundle.AmneziaWGMaterial != nil {
		material := *bundle.AmneziaWGMaterial
		material.ConnectionID, material.NodeID = v.ID, v.NodeID
		material.CreatedAt, material.UpdatedAt = t, t
		if _, err = tx.Exec(s.rebind(`insert into amneziawg_connection_materials(connection_id, node_id, client_public_key, client_private_key_encrypted, preshared_key_encrypted, assigned_ipv4, created_at, updated_at) values(?, ?, ?, ?, ?, ?, ?, ?)`), s.sqlArgs(material.ConnectionID, material.NodeID, material.ClientPublicKey, material.ClientPrivateKey, material.PresharedKey, material.AssignedIPv4, ts(t), ts(t))...); err != nil {
			return model.ConnectionBundle{}, err
		}
		bundle.AmneziaWGMaterial = &material
	}
	for i := range bundle.Configs {
		config := &bundle.Configs[i]
		config.ID, config.ConnectionID, config.Status = NewID("cfg"), v.ID, model.StatusActive
		config.CreatedAt, config.UpdatedAt = t, t
		if _, err = tx.Exec(s.rebind(`insert into issued_configs(id, connection_id, kind, slug, name, client, content_type, config_encrypted, status, created_at, updated_at) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), s.sqlArgs(config.ID, config.ConnectionID, config.Kind, config.Slug, config.Name, config.Client, config.ContentType, config.Config, config.Status, ts(t), ts(t))...); err != nil {
			return model.ConnectionBundle{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return model.ConnectionBundle{}, err
	}
	return bundle, nil
}

func validateConnectionBundle(node model.Node, bundle model.ConnectionBundle) error {
	connection := bundle.Connection
	if len(bundle.Configs) == 0 {
		return errors.New("connection requires at least one issued config")
	}
	for _, config := range bundle.Configs {
		if config.Kind == "" || strings.TrimSpace(config.Name) == "" || strings.TrimSpace(config.Config) == "" {
			return errors.New("issued config kind, name and content are required")
		}
	}
	switch node.Type {
	case model.NodeTypeNativeMasque:
		if connection.Protocol != model.ProtocolMasque || bundle.MasqueMaterial == nil || bundle.Hysteria2Material != nil || bundle.AmneziaWGMaterial != nil {
			return errors.New("native MASQUE connection requires only MASQUE material")
		}
		m := bundle.MasqueMaterial
		if err := (masqueprotocol.Credential{PasswordHash: m.PasswordHash, PublicKeySPKI: m.PublicKeySPKI}).Validate(); err != nil {
			return err
		}
		if (m.PasswordHash != "" && strings.TrimSpace(m.Password) == "") || (len(m.PublicKeySPKI) > 0 && m.Password != "") {
			return errors.New("MASQUE password must match credential mode")
		}
	case model.NodeTypeNativeHy2:
		if connection.Protocol != model.ProtocolHysteria2 || bundle.Hysteria2Material == nil || bundle.AmneziaWGMaterial != nil || bundle.MasqueMaterial != nil {
			return errors.New("native Hysteria2 connection requires only Hysteria2 material")
		}
		if strings.TrimSpace(bundle.Hysteria2Material.Password) == "" || strings.TrimSpace(bundle.Hysteria2Material.PasswordHash) == "" {
			return errors.New("native Hysteria2 connection password and password hash are required")
		}
	case model.NodeTypeNativeAmneziaWG:
		if connection.Protocol != model.ProtocolAmneziaWG || bundle.AmneziaWGMaterial == nil || bundle.Hysteria2Material != nil || bundle.MasqueMaterial != nil {
			return errors.New("native AmneziaWG connection requires only AmneziaWG material")
		}
		material := bundle.AmneziaWGMaterial
		if !material.NodeID.IsZero() && material.NodeID != connection.NodeID {
			return errors.New("native AmneziaWG connection material node mismatch")
		}
		if strings.TrimSpace(material.ClientPublicKey) == "" || strings.TrimSpace(material.ClientPrivateKey) == "" || strings.TrimSpace(material.PresharedKey) == "" || strings.TrimSpace(material.AssignedIPv4) == "" {
			return errors.New("native AmneziaWG connection material is incomplete")
		}
	default:
		return fmt.Errorf("unsupported connection node type %q", node.Type)
	}
	return nil
}

func (s *SQLStore) GetConnection(id util.UUID) (model.Connection, error) {
	return scanConnection(s.queryRow(connectionSelect+` where id = ?`, id))
}

func (s *SQLStore) ListConnections() []model.Connection {
	rows, err := s.query(connectionSelect + ` order by created_at, id`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []model.Connection
	for rows.Next() {
		v, err := scanConnection(rows)
		if err == nil {
			out = append(out, v)
		}
	}
	return out
}

const connectionSelect = `select id, user_id, node_id, name, protocol, desired_status, applied_status, desired_version_ms, applied_version_ms, last_error_id, created_at, updated_at from connections`

func (s *SQLStore) UpdateConnectionDesiredStatus(id util.UUID, status model.ConnectionStatus) (model.Connection, error) {
	if status != model.ConnectionStatusActive && status != model.ConnectionStatusHeld && status != model.ConnectionStatusDeleted {
		return model.Connection{}, fmt.Errorf("unsupported connection desired status %q", status)
	}
	t := now()
	version := t.UnixMilli()
	_, err := s.exec(`update connections set desired_status = ?, desired_version_ms = case when desired_version_ms >= ? then desired_version_ms + 1 else ? end, last_error_id=null, updated_at = ? where id = ?`, status, version, version, ts(t), id)
	if err != nil {
		return model.Connection{}, err
	}
	return s.GetConnection(id)
}

func (s *SQLStore) FinalizeConnectionsForAuthSnapshot(nodeID util.UUID, userID util.UUID, appliedVersionMS int64) ([]model.Connection, error) {
	rows, err := s.query(connectionSelect+` where node_id = ? and user_id = ? and desired_version_ms <= ? and (applied_status != desired_status or applied_version_ms < desired_version_ms) order by id`, nodeID, userID, appliedVersionMS)
	if err != nil {
		return nil, err
	}
	var candidates []model.Connection
	for rows.Next() {
		v, scanErr := scanConnection(rows)
		if scanErr != nil {
			rows.Close()
			return nil, scanErr
		}
		candidates = append(candidates, v)
	}
	if err = rows.Close(); err != nil {
		return nil, err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	for i := range candidates {
		v := &candidates[i]
		if _, err = tx.Exec(s.rebind(`update connections set applied_status = desired_status, applied_version_ms = desired_version_ms, last_error_id=null, updated_at = ? where id = ? and desired_version_ms <= ?`), s.sqlArgs(ts(now()), v.ID, appliedVersionMS)...); err != nil {
			return nil, err
		}
		v.AppliedStatus = v.DesiredStatus
		v.AppliedVersionMS = v.DesiredVersionMS
		if v.DesiredStatus == model.ConnectionStatusDeleted {
			if _, err = tx.Exec(s.rebind(`update issued_configs set status = ?, updated_at = ? where connection_id = ? and status != ?`), s.sqlArgs(model.StatusDeleted, ts(now()), v.ID, model.StatusDeleted)...); err != nil {
				return nil, err
			}
		}
	}
	if err = tx.Commit(); err != nil {
		return nil, err
	}
	return candidates, nil
}

func (s *SQLStore) CountActiveConnectionsForUser(userID util.UUID) (int, error) {
	var count int
	err := s.queryRow(`select count(*) from connections where user_id = ? and desired_status != ?`, userID, model.StatusDeleted).Scan(&count)
	return count, err
}

func (s *SQLStore) CreateHysteria2NodeConfig(v model.Hysteria2NodeConfig) (model.Hysteria2NodeConfig, error) {
	t := now()
	if v.EndpointPort == 0 {
		v.EndpointPort = 443
	}
	if v.ObfsType == "" && v.ObfsEnabled {
		v.ObfsType = "salamander"
	}
	if v.ConfigVersionMS == 0 {
		v.ConfigVersionMS = t.UnixMilli()
	}
	v.CreatedAt = t
	v.UpdatedAt = t
	_, err := s.exec(`insert into hysteria2_node_configs(node_id, endpoint_host, endpoint_port, obfs_enabled, obfs_type, obfs_password_encrypted, use_ipv6, masquerade_url, config_version_ms, created_at, updated_at, settings_encrypted, applied_config_version_ms, config_error_id, masquerade_fileset_id) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		v.NodeID, v.EndpointHost, v.EndpointPort, boolInt(v.ObfsEnabled), v.ObfsType, v.ObfsPassword, boolInt(v.UseIPv6), v.MasqueradeURL, v.ConfigVersionMS, ts(v.CreatedAt), ts(v.UpdatedAt), v.SettingsJSON, v.AppliedConfigVersionMS, v.ConfigErrorID, v.MasqueradeFileSetID)
	return v, err
}

func (s *SQLStore) GetHysteria2NodeConfig(nodeID util.UUID) (model.Hysteria2NodeConfig, error) {
	return scanHysteria2NodeConfig(s.queryRow(`select node_id, endpoint_host, endpoint_port, obfs_enabled, obfs_type, obfs_password_encrypted, use_ipv6, masquerade_url, config_version_ms, created_at, updated_at, settings_encrypted, applied_config_version_ms, config_error_id,masquerade_fileset_id from hysteria2_node_configs where node_id = ?`, nodeID))
}

func (s *SQLStore) GetHysteria2ConnectionMaterial(connectionID util.UUID) (model.Hysteria2ConnectionMaterial, error) {
	return scanHysteria2ConnectionMaterial(s.queryRow(`select connection_id, password_encrypted, password_hash, created_at, updated_at from hysteria2_connection_materials where connection_id = ?`, connectionID))
}

func (s *SQLStore) ListHysteriaSyncConnections(ctx context.Context, nodeID util.UUID, query agentprotocol.Query) ([]agentprotocol.StoredConnection[string], error) {
	return s.listPasswordSyncConnections(ctx, nodeID, query, model.ProtocolHysteria2, "hysteria2_connection_materials")
}
func (s *SQLStore) ListMasqueSyncConnections(ctx context.Context, nodeID util.UUID, query agentprotocol.Query) ([]agentprotocol.StoredConnection[masqueprotocol.Credential], error) {
	filter, args, err := syncQuery(nodeID, model.ProtocolMasque, query, `u.status='active' and c.desired_status='active'`)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, s.rebind(`select c.id,c.desired_status,c.desired_version_ms,u.status,coalesce(m.password_hash,''),coalesce(m.public_key_spki,'') from connections c join users u on u.id=c.user_id left join masque_connection_materials m on m.connection_id=c.id`+filter), s.sqlArgs(args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agentprotocol.StoredConnection[masqueprotocol.Credential]
	for rows.Next() {
		var c agentprotocol.StoredConnection[masqueprotocol.Credential]
		var desired model.ConnectionStatus
		var user model.UserStatus
		var key string
		if err = rows.Scan(&c.ConnectionID, &desired, &c.UpdatedAtMS, &user, &c.Material.PasswordHash, &key); err != nil {
			return nil, err
		}
		c.Active = user == model.UserStatusActive && desired == model.ConnectionStatusActive
		if c.Active {
			c.Material.PublicKeySPKI, err = base64.StdEncoding.Strict().DecodeString(key)
			if err != nil {
				return nil, errors.New("invalid stored MASQUE public key")
			}
			if err = c.Material.Validate(); err != nil {
				return nil, err
			}
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
func (s *SQLStore) listPasswordSyncConnections(ctx context.Context, nodeID util.UUID, query agentprotocol.Query, protocol model.Protocol, table string) ([]agentprotocol.StoredConnection[string], error) {
	filter, args, err := syncQuery(nodeID, protocol, query, `a.status='active' and c.desired_status='active' and coalesce(m.password_hash,'')<>''`)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, s.rebind(`select c.id, c.desired_status, c.desired_version_ms, a.status, coalesce(m.password_hash,'') from connections c join users a on a.id = c.user_id left join `+table+` m on m.connection_id = c.id`+filter), s.sqlArgs(args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agentprotocol.StoredConnection[string]
	for rows.Next() {
		var id util.UUID
		var passwordHash string
		var desired model.ConnectionStatus
		var userStatus model.UserStatus
		var version int64
		if err = rows.Scan(&id, &desired, &version, &userStatus, &passwordHash); err != nil {
			return nil, err
		}
		out = append(out, agentprotocol.StoredConnection[string]{ConnectionID: id, Active: userStatus == model.UserStatusActive && desired == model.ConnectionStatusActive && passwordHash != "", UpdatedAtMS: version, Material: passwordHash})
	}
	return out, rows.Err()
}

func defaultAmneziaWGNodeConfig(v model.AmneziaWGNodeConfig) model.AmneziaWGNodeConfig {
	t := now()
	if v.EndpointPort == 0 {
		v.EndpointPort = 443
	}
	if v.ListenPort == 0 {
		v.ListenPort = v.EndpointPort
	}
	if v.ServerIPv4 == "" {
		v.ServerIPv4 = "10.8.1.1"
	}
	if v.ClientIPv4CIDR == "" {
		v.ClientIPv4CIDR = "10.8.1.0/24"
	}
	if v.FirstClientIPv4 == "" {
		v.FirstClientIPv4 = "10.8.1.2"
	}
	if v.LastClientIPv4 == "" {
		v.LastClientIPv4 = "10.8.1.254"
	}
	if v.DNS == "" {
		v.DNS = "1.1.1.1, 1.0.0.1"
	}
	if v.MTU == 0 {
		v.MTU = 1376
	}
	if v.PersistentKeepalive == 0 {
		v.PersistentKeepalive = 25
	}
	if v.ClientRouteAllowedIPs == "" {
		v.ClientRouteAllowedIPs = "0.0.0.0/0"
	}
	if v.ConfigVersionMS == 0 {
		v.ConfigVersionMS = t.UnixMilli()
	}
	v.CreatedAt, v.UpdatedAt = t, t
	return v
}

const amneziaWGConfigColumns = `node_id, endpoint_host, endpoint_port, listen_port, server_ipv4, client_ipv4_cidr, first_client_ipv4, last_client_ipv4, dns, mtu, persistent_keepalive, client_route_allowed_ips, server_private_key_encrypted, server_public_key, jc, jmin, jmax, s1, s2, s3, s4, h1, h2, h3, h4, i1, i2, i3, i4, i5, config_version_ms, created_at, updated_at, header_protection_key_encrypted, content_padding_addition, timings_json, random_trailers, disable_cookies, applied_config_version_ms, config_error_id, client_route_mode, client_excluded_routes, blocked_countries_json, protect_internal, outgoing_ipv6`

func (s *SQLStore) CreateAmneziaWGNodeConfig(v model.AmneziaWGNodeConfig) (model.AmneziaWGNodeConfig, error) {
	v = defaultAmneziaWGNodeConfig(v)
	_, err := s.exec(`insert into amneziawg_node_configs(`+amneziaWGConfigColumns+`) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, amneziaWGConfigArgs(v)...)
	return v, err
}

func (s *SQLStore) CreateNativeAmneziaWGNode(node model.Node, config model.AmneziaWGNodeConfig) (model.Node, model.AmneziaWGNodeConfig, error) {
	node = defaultNode(node)
	config.NodeID = node.ID
	config = defaultAmneziaWGNodeConfig(config)
	tx, err := s.db.Begin()
	if err != nil {
		return model.Node{}, model.AmneziaWGNodeConfig{}, err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(s.rebind(`insert into nodes(id, name, type, region, status, created_at, updated_at) values(?, ?, ?, ?, ?, ?, ?)`), s.sqlArgs(node.ID, node.Name, node.Type, node.Region, node.Status, ts(node.CreatedAt), ts(node.UpdatedAt))...); err != nil {
		return model.Node{}, model.AmneziaWGNodeConfig{}, err
	}
	if _, err = tx.Exec(s.rebind(`insert into amneziawg_node_configs(`+amneziaWGConfigColumns+`) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`), s.sqlArgs(amneziaWGConfigArgs(config)...)...); err != nil {
		return model.Node{}, model.AmneziaWGNodeConfig{}, err
	}
	if err = tx.Commit(); err != nil {
		return model.Node{}, model.AmneziaWGNodeConfig{}, err
	}
	return node, config, nil
}

func amneziaWGConfigArgs(v model.AmneziaWGNodeConfig) []any {
	return []any{v.NodeID, v.EndpointHost, v.EndpointPort, v.ListenPort, v.ServerIPv4, v.ClientIPv4CIDR, v.FirstClientIPv4, v.LastClientIPv4, v.DNS, v.MTU, v.PersistentKeepalive, v.ClientRouteAllowedIPs, v.ServerPrivateKey, v.ServerPublicKey, v.JC, v.JMin, v.JMax, v.S1, v.S2, v.S3, v.S4, v.H1, v.H2, v.H3, v.H4, v.I1, v.I2, v.I3, v.I4, v.I5, v.ConfigVersionMS, ts(v.CreatedAt), ts(v.UpdatedAt), v.HeaderProtectionKey, v.ContentPaddingAddition, v.TimingsJSON, v.RandomTrailers, v.DisableCookies, v.AppliedConfigVersionMS, v.ConfigErrorID, v.ClientRouteMode, v.ClientExcludedRoutes, v.BlockedCountriesJSON, v.ProtectInternal, v.OutgoingIPv6}
}

func (s *SQLStore) GetAmneziaWGNodeConfig(nodeID util.UUID) (model.AmneziaWGNodeConfig, error) {
	return scanAmneziaWGNodeConfig(s.queryRow(`select `+amneziaWGConfigColumns+` from amneziawg_node_configs where node_id = ?`, nodeID))
}

func (s *SQLStore) GetAmneziaWGConnectionMaterial(connectionID util.UUID) (model.AmneziaWGConnectionMaterial, error) {
	return scanAmneziaWGConnectionMaterial(s.queryRow(amneziaWGMaterialSelect+` where connection_id = ?`, connectionID))
}

func (s *SQLStore) ListAmneziaWGConnectionMaterials(nodeID util.UUID) ([]model.AmneziaWGConnectionMaterial, error) {
	rows, err := s.query(amneziaWGMaterialSelect+` where node_id = ? order by assigned_ipv4, connection_id`, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.AmneziaWGConnectionMaterial
	for rows.Next() {
		v, err := scanAmneziaWGConnectionMaterial(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

const amneziaWGMaterialSelect = `select connection_id, node_id, client_public_key, client_private_key_encrypted, preshared_key_encrypted, assigned_ipv4, created_at, updated_at from amneziawg_connection_materials`

func (s *SQLStore) ListAmneziaWGSyncConnections(ctx context.Context, nodeID util.UUID, query agentprotocol.Query) ([]agentprotocol.StoredConnection[model.AmneziaWGSyncMaterial], error) {
	filter, args, err := syncQuery(nodeID, model.ProtocolAmneziaWG, query, `a.status='active' and c.desired_status='active' and m.connection_id is not null`)
	if err != nil {
		return nil, err
	}
	var config model.AmneziaWGNodeConfig
	err = s.queryRow(`select persistent_keepalive, outgoing_ipv6 from amneziawg_node_configs where node_id=?`, nodeID).Scan(&config.PersistentKeepalive, &config.OutgoingIPv6)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.QueryContext(ctx, s.rebind(`select c.id, c.node_id, c.desired_status, c.desired_version_ms, a.status, coalesce(m.client_public_key,''), coalesce(m.preshared_key_encrypted,''), coalesce(m.assigned_ipv4,''), m.connection_id is not null from connections c join users a on a.id=c.user_id left join amneziawg_connection_materials m on m.connection_id=c.id`+filter), s.sqlArgs(args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []agentprotocol.StoredConnection[model.AmneziaWGSyncMaterial]
	for rows.Next() {
		var connection model.Connection
		var material model.AmneziaWGConnectionMaterial
		var userStatus model.UserStatus
		var hasMaterial bool
		if err = rows.Scan(&connection.ID, &connection.NodeID, &connection.DesiredStatus, &connection.DesiredVersionMS, &userStatus, &material.ClientPublicKey, &material.PresharedKey, &material.AssignedIPv4, &hasMaterial); err != nil {
			return nil, err
		}
		if hasMaterial {
			material.ConnectionID, material.NodeID = connection.ID, connection.NodeID
		}
		active := userStatus == model.UserStatusActive && connection.DesiredStatus == model.ConnectionStatusActive && !material.ConnectionID.IsZero()
		out = append(out, agentprotocol.StoredConnection[model.AmneziaWGSyncMaterial]{ConnectionID: connection.ID, Active: active, UpdatedAtMS: connection.DesiredVersionMS, Material: model.AmneziaWGSyncMaterial{ConnectionID: connection.ID, NodeID: nodeID, DesiredStatus: connection.DesiredStatus, ClientPublicKey: material.ClientPublicKey, PresharedKey: material.PresharedKey, AssignedIPv4: material.AssignedIPv4, PersistentKeepalive: config.PersistentKeepalive, OutgoingIPv6: config.OutgoingIPv6}})
	}
	return out, rows.Err()
}

func (s *SQLStore) CreateUserPortalToken(v model.UserPortalToken) (model.UserPortalToken, error) {
	user, err := s.GetUser(v.UserID)
	if err != nil {
		return model.UserPortalToken{}, err
	}
	if user.System {
		return model.UserPortalToken{}, errors.New("system users do not have a client page")
	}
	encrypted, err := s.encryptToken(v.Token)
	if err != nil {
		return model.UserPortalToken{}, err
	}
	t := now()
	if v.ID.IsZero() {
		v.ID = NewID("apt")
	}
	if v.Status == "" {
		v.Status = model.StatusActive
	}
	v.CreatedAt, v.UpdatedAt = t, t
	r := userPortalTokenRecord(v)
	r.TokenEncrypted = encrypted
	_, err = s.exec(`insert into user_portal_tokens(id, user_id, token_encrypted, token_hash, status, expires_at, last_used_at, created_at, updated_at) values(?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.ID, r.UserID, r.TokenEncrypted, r.TokenHash, r.Status, tsOrNil(r.ExpiresAt), tsOrNil(r.LastUsedAt), ts(t), ts(t))
	return v, err
}

func (s *SQLStore) ListUserPortalTokens() ([]model.UserPortalToken, error) {
	rows, err := s.query(userPortalTokenSelect + ` order by created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.UserPortalToken
	for rows.Next() {
		v, err := s.scanUserPortalToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *SQLStore) GetUserPortalTokenByHash(hash digest.SHA256) (model.UserPortalToken, error) {
	return s.scanUserPortalToken(s.queryRow(userPortalTokenSelect+` where token_hash = ?`, hash))
}

func (s *SQLStore) TouchUserPortalToken(id util.UUID) error {
	_, err := s.exec(`update user_portal_tokens set last_used_at = ?, updated_at = ? where id = ?`, ts(now()), ts(now()), id)
	return err
}

const userPortalTokenSelect = `select id, user_id, token_encrypted, token_hash, status, expires_at, last_used_at, created_at, updated_at from user_portal_tokens`

func (s *SQLStore) CreateConnectionSubscriptionToken(v model.ConnectionSubscriptionToken) (model.ConnectionSubscriptionToken, error) {
	c, e := s.GetConnection(v.ConnectionID)
	if e != nil {
		return model.ConnectionSubscriptionToken{}, e
	}
	u, e := s.GetUser(c.UserID)
	if e != nil {
		return model.ConnectionSubscriptionToken{}, e
	}
	if u.System {
		return model.ConnectionSubscriptionToken{}, errors.New("system connections do not have subscriptions")
	}
	encrypted, err := s.encryptToken(v.Token)
	if err != nil {
		return model.ConnectionSubscriptionToken{}, err
	}
	t := now()
	if v.ID.IsZero() {
		v.ID = NewID("cst")
	}
	if v.Status == "" {
		v.Status = model.StatusActive
	}
	v.CreatedAt, v.UpdatedAt = t, t
	r := connectionSubscriptionTokenRecord(v)
	r.TokenEncrypted = encrypted
	_, err = s.exec(`insert into connection_subscription_tokens(id, connection_id, token_encrypted, token_hash, status, expires_at, last_used_at, created_at, updated_at) values(?, ?, ?, ?, ?, ?, ?, ?, ?)`, r.ID, r.ConnectionID, r.TokenEncrypted, r.TokenHash, r.Status, tsOrNil(r.ExpiresAt), tsOrNil(r.LastUsedAt), ts(t), ts(t))
	return v, err
}

func (s *SQLStore) ListConnectionSubscriptionTokens() ([]model.ConnectionSubscriptionToken, error) {
	rows, err := s.query(connectionSubscriptionTokenSelect + ` order by created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.ConnectionSubscriptionToken
	for rows.Next() {
		v, err := s.scanConnectionSubscriptionToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *SQLStore) GetConnectionSubscriptionTokenByHash(hash digest.SHA256) (model.ConnectionSubscriptionToken, error) {
	return s.scanConnectionSubscriptionToken(s.queryRow(connectionSubscriptionTokenSelect+` where token_hash = ?`, hash))
}

func (s *SQLStore) TouchConnectionSubscriptionToken(id util.UUID) error {
	_, err := s.exec(`update connection_subscription_tokens set last_used_at = ?, updated_at = ? where id = ?`, ts(now()), ts(now()), id)
	return err
}

const connectionSubscriptionTokenSelect = `select id, connection_id, token_encrypted, token_hash, status, expires_at, last_used_at, created_at, updated_at from connection_subscription_tokens`

func (s *SQLStore) CreateShortLink(v model.ShortLink) (model.ShortLink, error) {
	if v.ID.IsZero() {
		var err error
		v.ID, err = accesstoken.New()
		if err != nil {
			return model.ShortLink{}, err
		}
	}
	if v.Status == "" {
		v.Status = model.StatusActive
	}
	v.CreatedAt = now()
	_, err := s.exec(`insert into short_links(id, subscription_token_id, profile, encrypted_url, status, created_at) values(?, ?, ?, ?, ?, ?)`, v.ID, v.SubscriptionTokenID, v.Profile, v.EncryptedURL, v.Status, ts(v.CreatedAt))
	return v, err
}

func (s *SQLStore) GetShortLink(id accesstoken.Token) (model.ShortLink, error) {
	return scanShortLink(s.queryRow(shortLinkSelect+` where id = ?`, id))
}

func (s *SQLStore) GetShortLinkByTokenProfile(tokenID util.UUID, profile string) (model.ShortLink, error) {
	return scanShortLink(s.queryRow(shortLinkSelect+` where subscription_token_id = ? and profile = ?`, tokenID, profile))
}

const shortLinkSelect = `select id, subscription_token_id, profile, encrypted_url, status, created_at from short_links`

func (s *SQLStore) Summary(userID util.UUID) (model.UserSummary, error) {
	user, err := s.GetUser(userID)
	if err != nil {
		return model.UserSummary{}, err
	}
	connections, err := s.UserConnections(userID)
	if err != nil {
		return model.UserSummary{}, err
	}
	var configs []model.IssuedConfig
	rows, err := s.query(`select id,connection_id,kind,slug,name,client,content_type,config_encrypted,status,created_at,updated_at from issued_configs where connection_id in (select id from connections where user_id=?) order by created_at,id`, userID)
	if err != nil {
		return model.UserSummary{}, err
	}
	for rows.Next() {
		config, err := scanConfig(rows)
		if err != nil {
			rows.Close()
			return model.UserSummary{}, err
		}
		configs = append(configs, config)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return model.UserSummary{}, err
	}
	var profiles []model.ConfigProfile
	rows, err = s.query(`select id,protocol,kind,slug,name,client,content_type,config_template,status,created_at,updated_at from config_profiles where status='active' and protocol in (select protocol from connections where user_id=? and desired_status<>'deleted') order by protocol,slug`, userID)
	if err != nil {
		return model.UserSummary{}, err
	}
	defer rows.Close()
	for rows.Next() {
		profile, err := scanProfile(rows)
		if err != nil {
			return model.UserSummary{}, err
		}
		profiles = append(profiles, profile)
	}
	if err := rows.Err(); err != nil {
		return model.UserSummary{}, err
	}
	return model.UserSummary{User: user, Connections: connections, Configs: configs, Profiles: profiles, Generated: now()}, nil
}

func scanNode(row scanner) (model.Node, error) {
	var v model.Node
	var created, updated string
	err := row.Scan(&v.ID, &v.Name, &v.Type, &v.Region, &v.Status, &created, &updated)
	v.CreatedAt, v.UpdatedAt = parseTS(created), parseTS(updated)
	return v, convertErr(err)
}

func scanNodeInstance(row scanner) (model.NodeInstance, error) {
	var v model.NodeInstance
	var created, updated string
	var activated, retired sql.NullString
	err := row.Scan(&v.ID, &v.NodeID, &v.Host, &v.SSHPort, &v.SSHUser, &v.SSHKey, &v.Status, &created, &updated, &activated, &retired)
	v.CreatedAt, v.UpdatedAt = parseTS(created), parseTS(updated)
	v.ActivatedAt, v.RetiredAt = parseNullTS(activated), parseNullTS(retired)
	return v, convertErr(err)
}

func scanAgentInstallation(row scanner) (model.AgentInstallation, error) {
	var v model.AgentInstallation
	var notBefore, notAfter sql.NullString
	var created, updated string
	err := row.Scan(&v.ID, &v.NodeInstanceID, &v.AgentType, &v.Status, &v.CertificateFingerprintSHA256, &v.CertificateSerial, &notBefore, &notAfter, &created, &updated)
	v.CertificateNotBefore, v.CertificateNotAfter = parseNullTS(notBefore), parseNullTS(notAfter)
	v.CreatedAt, v.UpdatedAt = parseTS(created), parseTS(updated)
	return v, convertErr(err)
}

func scanConnection(row scanner) (model.Connection, error) {
	var v model.Connection
	var created, updated string
	err := row.Scan(&v.ID, &v.UserID, &v.NodeID, &v.Name, &v.Protocol, &v.DesiredStatus, &v.AppliedStatus, &v.DesiredVersionMS, &v.AppliedVersionMS, &v.LastErrorID, &created, &updated)
	v.CreatedAt, v.UpdatedAt = parseTS(created), parseTS(updated)
	return v, convertErr(err)
}

func scanHysteria2NodeConfig(row scanner) (model.Hysteria2NodeConfig, error) {
	var v model.Hysteria2NodeConfig
	var obfs, ipv6 int
	var created, updated string
	err := row.Scan(&v.NodeID, &v.EndpointHost, &v.EndpointPort, &obfs, &v.ObfsType, &v.ObfsPassword, &ipv6, &v.MasqueradeURL, &v.ConfigVersionMS, &created, &updated, &v.SettingsJSON, &v.AppliedConfigVersionMS, &v.ConfigErrorID, &v.MasqueradeFileSetID)
	v.ObfsEnabled, v.UseIPv6 = obfs != 0, ipv6 != 0
	v.CreatedAt, v.UpdatedAt = parseTS(created), parseTS(updated)
	return v, convertErr(err)
}

func scanHysteria2ConnectionMaterial(row scanner) (model.Hysteria2ConnectionMaterial, error) {
	var v model.Hysteria2ConnectionMaterial
	var created, updated string
	err := row.Scan(&v.ConnectionID, &v.Password, &v.PasswordHash, &created, &updated)
	v.CreatedAt, v.UpdatedAt = parseTS(created), parseTS(updated)
	return v, convertErr(err)
}

func scanAmneziaWGNodeConfig(row scanner) (model.AmneziaWGNodeConfig, error) {
	var v model.AmneziaWGNodeConfig
	var created, updated string
	err := row.Scan(&v.NodeID, &v.EndpointHost, &v.EndpointPort, &v.ListenPort, &v.ServerIPv4, &v.ClientIPv4CIDR, &v.FirstClientIPv4, &v.LastClientIPv4, &v.DNS, &v.MTU, &v.PersistentKeepalive, &v.ClientRouteAllowedIPs, &v.ServerPrivateKey, &v.ServerPublicKey, &v.JC, &v.JMin, &v.JMax, &v.S1, &v.S2, &v.S3, &v.S4, &v.H1, &v.H2, &v.H3, &v.H4, &v.I1, &v.I2, &v.I3, &v.I4, &v.I5, &v.ConfigVersionMS, &created, &updated, &v.HeaderProtectionKey, &v.ContentPaddingAddition, &v.TimingsJSON, &v.RandomTrailers, &v.DisableCookies, &v.AppliedConfigVersionMS, &v.ConfigErrorID, &v.ClientRouteMode, &v.ClientExcludedRoutes, &v.BlockedCountriesJSON, &v.ProtectInternal, &v.OutgoingIPv6)
	v.CreatedAt, v.UpdatedAt = parseTS(created), parseTS(updated)
	return v, convertErr(err)
}

func scanAmneziaWGConnectionMaterial(row scanner) (model.AmneziaWGConnectionMaterial, error) {
	var v model.AmneziaWGConnectionMaterial
	var created, updated string
	err := row.Scan(&v.ConnectionID, &v.NodeID, &v.ClientPublicKey, &v.ClientPrivateKey, &v.PresharedKey, &v.AssignedIPv4, &created, &updated)
	v.CreatedAt, v.UpdatedAt = parseTS(created), parseTS(updated)
	return v, convertErr(err)
}

func (s *SQLStore) scanUserPortalToken(row scanner) (model.UserPortalToken, error) {
	var v record.UserPortalToken
	var expires, lastUsed sql.NullString
	var created, updated string
	err := row.Scan(&v.ID, &v.UserID, &v.TokenEncrypted, &v.TokenHash, &v.Status, &expires, &lastUsed, &created, &updated)
	v.ExpiresAt, v.LastUsedAt = parseNullTS(expires), parseNullTS(lastUsed)
	v.CreatedAt, v.UpdatedAt = parseTS(created), parseTS(updated)
	if err != nil {
		return model.UserPortalToken{}, convertErr(err)
	}
	result := userPortalTokenModel(v)
	result.Token, err = s.decryptToken(v.TokenEncrypted)
	return result, err
}

func (s *SQLStore) scanConnectionSubscriptionToken(row scanner) (model.ConnectionSubscriptionToken, error) {
	var v record.ConnectionSubscriptionToken
	var expires, lastUsed sql.NullString
	var created, updated string
	err := row.Scan(&v.ID, &v.ConnectionID, &v.TokenEncrypted, &v.TokenHash, &v.Status, &expires, &lastUsed, &created, &updated)
	v.ExpiresAt, v.LastUsedAt = parseNullTS(expires), parseNullTS(lastUsed)
	v.CreatedAt, v.UpdatedAt = parseTS(created), parseTS(updated)
	if err != nil {
		return model.ConnectionSubscriptionToken{}, convertErr(err)
	}
	result := connectionSubscriptionTokenModel(v)
	result.Token, err = s.decryptToken(v.TokenEncrypted)
	return result, err
}

func scanShortLink(row scanner) (model.ShortLink, error) {
	var v model.ShortLink
	var created string
	err := row.Scan(&v.ID, &v.SubscriptionTokenID, &v.Profile, &v.EncryptedURL, &v.Status, &created)
	v.CreatedAt = parseTS(created)
	return v, convertErr(err)
}
