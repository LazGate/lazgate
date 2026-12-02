package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
)

func (s *SQLStore) GetNodeNetworkSettings(ctx context.Context, id util.UUID) (*provisioning.NetworkSettings, error) {
	var raw string
	err := s.db.QueryRowContext(ctx, s.rebind("select settings from node_network_settings where node_id=?"), s.sqlArgs(id)...).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var v provisioning.NetworkSettings
	err = json.Unmarshal([]byte(raw), &v)
	return &v, err
}
func (s *SQLStore) SaveNodeNetworkSettings(ctx context.Context, id util.UUID, v *provisioning.NetworkSettings) error {
	raw, err := json.Marshal(networkPreferences(v))
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, s.rebind("insert into node_network_settings(node_id,settings) values(?,?) on conflict(node_id) do update set settings=excluded.settings"), s.sqlArgs(id, string(raw))...)
	return err
}
func (s *SecureStore) GetNodeNetworkSettings(ctx context.Context, id util.UUID) (*provisioning.NetworkSettings, error) {
	return s.inner.GetNodeNetworkSettings(ctx, id)
}
func (s *SecureStore) SaveNodeNetworkSettings(ctx context.Context, id util.UUID, v *provisioning.NetworkSettings) error {
	return s.inner.SaveNodeNetworkSettings(ctx, id, v)
}
func (s *SQLStore) saveNodeNetworkSettingsTx(tx *sql.Tx, id util.UUID, v *provisioning.NetworkSettings) error {
	if v == nil {
		return nil
	}
	raw, err := json.Marshal(networkPreferences(v))
	if err != nil {
		return err
	}
	_, err = tx.Exec(s.rebind("insert into node_network_settings(node_id,settings) values(?,?) on conflict(node_id) do update set settings=excluded.settings"), s.sqlArgs(id, string(raw))...)
	return err
}

// Confirmation belongs to one operation, never to future edits or automatic refreshes.
func networkPreferences(v *provisioning.NetworkSettings) *provisioning.NetworkSettings {
	if v == nil {
		return nil
	}
	copy := *v
	if v.DDNS != nil {
		binding := *v.DDNS
		binding.PlanID = util.UUID{}
		binding.AdoptExisting = false
		binding.ExpectedRecords = nil
		copy.DDNS = &binding
	}
	return &copy
}
