package store

import (
	"encoding/json"
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"laz/internal/common/util"

	"laz/internal/server/common/model"
)

func (s *SQLStore) PrepareAgentSettings(id util.UUID) (*cp.AgentSettings, error) {
	// An earlier bootstrap snapshot is immutable: repeating installation cannot
	// advance the delivery marker past settings applied to the already running agent.
	v, err := s.GetAgentSettings()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	_, err = s.exec(`insert into agent_settings_delivery(installation_id,bootstrap_payload,scheduled_revision) values(?,?,?) on conflict(installation_id) do nothing`, id, string(raw), v.Revision)
	if err != nil {
		return nil, err
	}
	var saved string
	if err = s.queryRow(`select bootstrap_payload from agent_settings_delivery where installation_id=?`, id).Scan(&saved); err != nil {
		return nil, err
	}
	return protocol.DecodeAgentSettings([]byte(saved))
}
func (s *SQLStore) PendingAgentSettings() ([]model.PendingAgentSettings, error) {
	v, err := s.GetAgentSettings()
	if err != nil {
		return nil, err
	}
	rows, err := s.query(`select d.installation_id,i.node_id,n.type,n.name,d.applied_revision,d.bootstrap_payload,coalesce(d.applied_payload,'') from agent_settings_delivery d join agent_installations a on a.id=d.installation_id join node_instances i on i.id=a.node_instance_id join nodes n on n.id=i.node_id where d.scheduled_revision < ? and a.status='active' and i.status='active' and n.status='active'`, v.Revision)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.PendingAgentSettings
	for rows.Next() {
		var p model.PendingAgentSettings
		var typ, bootstrap, applied string
		var revision uint64
		if err = rows.Scan(&p.InstallationID, &p.NodeID, &typ, &p.NodeName, &revision, &bootstrap, &applied); err != nil {
			return nil, err
		}
		p.NodeType = model.NodeType(typ)
		p.Settings = v
		raw := applied
		if raw == "" {
			raw = bootstrap
		}
		previous, err := protocol.DecodeAgentSettings([]byte(raw))
		if err != nil {
			return nil, err
		}
		if revision == 0 || previous.Revision == revision {
			p.Previous = previous
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
func (s *SQLStore) MarkAgentSettingsScheduled(id util.UUID, revision uint64) error {
	_, err := s.exec(`update agent_settings_delivery set scheduled_revision=? where installation_id=? and scheduled_revision<?`, revision, id, revision)
	return err
}
func (s *SQLStore) MarkAgentSettingsApplied(id util.UUID, settings *cp.AgentSettings) error {
	if err := protocol.ValidateAgentSettings(settings); err != nil {
		return err
	}
	raw, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = s.exec(`update agent_settings_delivery set applied_revision=?,applied_payload=? where installation_id=? and applied_revision<=?`, settings.Revision, string(raw), id, settings.Revision)
	return err
}
func (s *SecureStore) PrepareAgentSettings(id util.UUID) (*cp.AgentSettings, error) {
	return s.inner.PrepareAgentSettings(id)
}
func (s *SecureStore) PendingAgentSettings() ([]model.PendingAgentSettings, error) {
	return s.inner.PendingAgentSettings()
}
func (s *SecureStore) MarkAgentSettingsScheduled(id util.UUID, r uint64) error {
	return s.inner.MarkAgentSettingsScheduled(id, r)
}
func (s *SecureStore) MarkAgentSettingsApplied(id util.UUID, r *cp.AgentSettings) error {
	return s.inner.MarkAgentSettingsApplied(id, r)
}
