package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/server/common/model"
)

func (s *SQLStore) GetAgentSettings() (*commonproto.AgentSettings, error) {
	v := (model.ApplicationSettings{}).WithTelemetryDefaults()
	var raw string
	revision := uint64(1)
	err := s.queryRow("select payload,revision from application_settings where id=1").Scan(&raw, &revision)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if err == nil {
		if err = json.Unmarshal([]byte(raw), &v); err != nil {
			return nil, err
		}
	}
	return &commonproto.AgentSettings{Revision: revision, Telemetry: &commonproto.AgentTelemetrySettings{RetentionDays: uint32(v.TelemetryRetentionDays), CollectionIntervalSeconds: uint32(v.TelemetryIntervalSeconds), HeartbeatIntervalSeconds: uint32(v.HeartbeatIntervalSeconds)}}, nil
}
func (s *SecureStore) GetAgentSettings() (*commonproto.AgentSettings, error) {
	return s.inner.GetAgentSettings()
}
