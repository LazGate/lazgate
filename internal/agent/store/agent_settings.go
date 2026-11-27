package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"google.golang.org/protobuf/proto"
	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"time"
)

func (s *DB) LoadAgentSettings(ctx context.Context) (*commonproto.AgentSettings, error) {
	var raw string
	err := s.queryRow(ctx, "select payload from agent_settings where id=1").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	v, err := protocol.DecodeAgentSettings([]byte(raw))
	if err != nil {
		return nil, err
	}
	return v, nil
}

func (s *DB) SaveAgentSettings(ctx context.Context, v *commonproto.AgentSettings) error {
	if err := protocol.ValidateAgentSettings(v); err != nil {
		return err
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, "insert into agent_settings(id,payload) values(1,?) on conflict(id) do update set payload=excluded.payload", string(raw))
	if err == nil {
		s.agentSettings.Store(proto.Clone(v).(*commonproto.AgentSettings))
	}
	return err
}

func (s *DB) TelemetryRetention() time.Duration {
	if v := s.agentSettings.Load(); v != nil {
		return time.Duration(v.Telemetry.RetentionDays) * 24 * time.Hour
	}
	return TelemetryRetention
}
func (s *DB) runtimeFreshness() time.Duration {
	if v := s.agentSettings.Load(); v != nil {
		return time.Duration(v.Telemetry.HeartbeatIntervalSeconds) * 3 * time.Second
	}
	return time.Minute
}
