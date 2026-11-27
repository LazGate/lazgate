package store

import (
	"database/sql"
	"encoding/base64"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

func (s *SQLStore) ListMasqueConfigSources(id util.UUID) ([]model.MasqueConfigSource, error) {
	rows, err := s.query(`select c.name,m.connection_id,m.password_encrypted,m.password_hash,m.public_key_spki,m.certificate_encrypted,m.private_key_encrypted from connections c join masque_connection_materials m on m.connection_id=c.id where c.node_id=? and c.desired_status!=? order by c.id`, id, model.ConnectionStatusDeleted)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []model.MasqueConfigSource{}
	for rows.Next() {
		var v model.MasqueConfigSource
		var public string
		m := &v.Material
		if err := rows.Scan(&v.Name, &m.ConnectionID, &m.Password, &m.PasswordHash, &public, &m.CertificatePEM, &m.PrivateKeyPEM); err != nil {
			return nil, err
		}
		m.PublicKeySPKI, err = base64.StdEncoding.DecodeString(public)
		if err != nil {
			return nil, err
		}
		items = append(items, v)
	}
	return items, rows.Err()
}

func (s *SecureStore) ListMasqueConfigSources(id util.UUID) ([]model.MasqueConfigSource, error) {
	items, err := s.inner.ListMasqueConfigSources(id)
	if err != nil {
		return nil, err
	}
	for n := range items {
		m := &items[n].Material
		for _, p := range []*string{&m.Password, &m.CertificatePEM, &m.PrivateKeyPEM} {
			if err = s.decrypt(p); err != nil {
				return nil, err
			}
		}
	}
	return items, nil
}

func (s *SecureStore) UpdateMasqueNodeConfig(c model.MasqueNodeConfig, expected int64, materials []model.MasqueConnectionMaterial, configs []model.IssuedConfig, network *provisioning.NetworkSettings) error {
	for _, p := range []*string{&c.SettingsJSON, &c.ClientCAKeyPEM} {
		if err := s.encrypt(p); err != nil {
			return err
		}
	}
	materials = append([]model.MasqueConnectionMaterial(nil), materials...)
	configs = append([]model.IssuedConfig(nil), configs...)
	for n := range materials {
		m := &materials[n]
		for _, p := range []*string{&m.Password, &m.CertificatePEM, &m.PrivateKeyPEM} {
			if err := s.encrypt(p); err != nil {
				return err
			}
		}
	}
	for n := range configs {
		if err := s.encrypt(&configs[n].Config); err != nil {
			return err
		}
	}
	return s.inner.UpdateMasqueNodeConfig(c, expected, materials, configs, network)
}

func (s *SQLStore) UpdateMasqueNodeConfig(c model.MasqueNodeConfig, expected int64, materials []model.MasqueConnectionMaterial, configs []model.IssuedConfig, network *provisioning.NetworkSettings) error {
	c.UpdatedAt = now()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec(s.rebind(`update masque_node_configs set endpoint_host=?,settings_encrypted=?,outgoing_ipv6=?,config_version_ms=?,updated_at=? where node_id=? and config_version_ms=?`), s.sqlArgs(c.EndpointHost, c.SettingsJSON, boolInt(c.OutgoingIPv6), c.ConfigVersionMS, ts(c.UpdatedAt), c.NodeID, expected)...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return storageerrors.ErrConflict
	}
	rows, err := tx.Query(s.rebind(`select id from connections where node_id=? and desired_status!=?`), s.sqlArgs(c.NodeID, model.ConnectionStatusDeleted)...)
	if err != nil {
		return err
	}
	ids := map[util.UUID]bool{}
	for rows.Next() {
		var id util.UUID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids[id] = true
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(ids) != len(materials) {
		return storageerrors.ErrConflict
	}
	seen := map[util.UUID]bool{}
	for _, m := range materials {
		if !ids[m.ConnectionID] || seen[m.ConnectionID] {
			return storageerrors.ErrConflict
		}
		seen[m.ConnectionID] = true
		var oldHash, oldKey string
		if err = tx.QueryRow(s.rebind(`select password_hash,public_key_spki from masque_connection_materials where connection_id=?`), s.sqlArgs(m.ConnectionID)...).Scan(&oldHash, &oldKey); err != nil {
			return err
		}
		key := base64.StdEncoding.EncodeToString(m.PublicKeySPKI)
		if _, err = tx.Exec(s.rebind(`update masque_connection_materials set password_encrypted=?,password_hash=?,public_key_spki=?,certificate_encrypted=?,private_key_encrypted=?,updated_at=? where connection_id=?`), s.sqlArgs(m.Password, m.PasswordHash, key, m.CertificatePEM, m.PrivateKeyPEM, ts(c.UpdatedAt), m.ConnectionID)...); err != nil {
			return err
		}
		if oldHash != m.PasswordHash || oldKey != key {
			if _, err = tx.Exec(s.rebind(`update connections set desired_version_ms=case when desired_version_ms>=? then desired_version_ms+1 else ? end,updated_at=? where id=?`), s.sqlArgs(c.ConfigVersionMS, c.ConfigVersionMS, ts(c.UpdatedAt), m.ConnectionID)...); err != nil {
				return err
			}
		}
		if _, err = tx.Exec(s.rebind(`update issued_configs set status=?,updated_at=? where connection_id=?`), s.sqlArgs(model.StatusDeleted, ts(c.UpdatedAt), m.ConnectionID)...); err != nil {
			return err
		}
	}
	for _, v := range configs {
		if !ids[v.ConnectionID] {
			return storageerrors.ErrConflict
		}
		var id util.UUID
		err = tx.QueryRow(s.rebind(`select id from issued_configs where connection_id=? and kind=? and slug=?`), s.sqlArgs(v.ConnectionID, v.Kind, v.Slug)...).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			_, err = tx.Exec(s.rebind(`insert into issued_configs(id,connection_id,kind,slug,name,client,content_type,config_encrypted,status,created_at,updated_at) values(?,?,?,?,?,?,?,?,?,?,?)`), s.sqlArgs(util.New(), v.ConnectionID, v.Kind, v.Slug, v.Name, v.Client, v.ContentType, v.Config, model.StatusActive, ts(c.UpdatedAt), ts(c.UpdatedAt))...)
		} else if err == nil {
			_, err = tx.Exec(s.rebind(`update issued_configs set name=?,client=?,content_type=?,config_encrypted=?,status=?,updated_at=? where id=?`), s.sqlArgs(v.Name, v.Client, v.ContentType, v.Config, model.StatusActive, ts(c.UpdatedAt), id)...)
		}
		if err != nil {
			return err
		}
	}
	if err = s.saveNodeNetworkSettingsTx(tx, c.NodeID, network); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) CreateMasqueNodeConfig(c model.MasqueNodeConfig) (model.MasqueNodeConfig, error) {
	c.CreatedAt, c.UpdatedAt = now(), now()
	if c.ConfigVersionMS == 0 {
		c.ConfigVersionMS = c.CreatedAt.UnixMilli()
	}
	_, err := s.exec(`insert into masque_node_configs(node_id,endpoint_host,settings_encrypted,outgoing_ipv6,client_ca_pem,client_ca_key_encrypted,config_version_ms,created_at,updated_at) values(?,?,?,?,?,?,?,?,?) on conflict(node_id) do nothing`, c.NodeID, c.EndpointHost, c.SettingsJSON, boolInt(c.OutgoingIPv6), c.ClientCAPEM, c.ClientCAKeyPEM, c.ConfigVersionMS, ts(c.CreatedAt), ts(c.UpdatedAt))
	if err != nil {
		return model.MasqueNodeConfig{}, err
	}
	return s.GetMasqueNodeConfig(c.NodeID)
}

func (s *SQLStore) GetMasqueNodeConfig(id util.UUID) (model.MasqueNodeConfig, error) {
	var c model.MasqueNodeConfig
	var created, updated string
	var ipv6 int
	err := s.queryRow(`select node_id,endpoint_host,settings_encrypted,outgoing_ipv6,client_ca_pem,client_ca_key_encrypted,config_version_ms,created_at,updated_at from masque_node_configs where node_id=?`, id).Scan(&c.NodeID, &c.EndpointHost, &c.SettingsJSON, &ipv6, &c.ClientCAPEM, &c.ClientCAKeyPEM, &c.ConfigVersionMS, &created, &updated)
	c.OutgoingIPv6 = ipv6 != 0
	c.CreatedAt = parseTS(created)
	c.UpdatedAt = parseTS(updated)
	return c, err
}

func (s *SecureStore) CreateMasqueNodeConfig(c model.MasqueNodeConfig) (model.MasqueNodeConfig, error) {
	for _, p := range []*string{&c.SettingsJSON, &c.ClientCAKeyPEM} {
		if err := s.encrypt(p); err != nil {
			return model.MasqueNodeConfig{}, err
		}
	}
	stored, err := s.inner.CreateMasqueNodeConfig(c)
	if err != nil {
		return model.MasqueNodeConfig{}, err
	}
	return s.decryptMasqueNodeConfig(stored)
}
func (s *SecureStore) GetMasqueNodeConfig(id util.UUID) (model.MasqueNodeConfig, error) {
	c, err := s.inner.GetMasqueNodeConfig(id)
	if err != nil {
		return model.MasqueNodeConfig{}, err
	}
	return s.decryptMasqueNodeConfig(c)
}
func (s *SecureStore) decryptMasqueNodeConfig(c model.MasqueNodeConfig) (model.MasqueNodeConfig, error) {
	for _, p := range []*string{&c.SettingsJSON, &c.ClientCAKeyPEM} {
		if err := s.decrypt(p); err != nil {
			return model.MasqueNodeConfig{}, err
		}
	}
	return c, nil
}
