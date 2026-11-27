package protocol

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	cp "laz/generated/nodeproto/agentcommon"
)

func DefaultAgentSettings() *cp.AgentSettings {
	return &cp.AgentSettings{Revision: 1, Telemetry: &cp.AgentTelemetrySettings{RetentionDays: 14, CollectionIntervalSeconds: 30, HeartbeatIntervalSeconds: 20}}
}
func ValidateAgentSettings(v *cp.AgentSettings) error {
	if v == nil || v.Revision == 0 || v.Telemetry == nil {
		return errors.New("agent settings require a positive revision and telemetry group")
	}
	t := v.Telemetry
	if t.RetentionDays < 1 || t.RetentionDays > 365 || t.CollectionIntervalSeconds < 5 || t.CollectionIntervalSeconds > 3600 || t.HeartbeatIntervalSeconds < 5 || t.HeartbeatIntervalSeconds > 3600 {
		return errors.New("invalid agent settings: retention 1–365 days, intervals 5–3600 seconds")
	}
	return nil
}

// DecodeAgentSettings seeds individual missing fields, while rejecting explicit invalid values.
func DecodeAgentSettings(raw []byte) (*cp.AgentSettings, error) {
	if trimmed := bytes.TrimSpace(raw); len(trimmed) == 0 || trimmed[0] != '{' {
		return nil, errors.New("agent settings must be an object")
	}
	v := DefaultAgentSettings()
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return nil, err
	}
	var extra any
	if err := d.Decode(&extra); err != io.EOF {
		return nil, errors.New("unexpected trailing agent settings data")
	}
	if err := ValidateAgentSettings(v); err != nil {
		return nil, err
	}
	return v, nil
}
