package model

import (
	"laz/internal/common/protocol"
	"time"
)

// OperationJournalRetention is internal policy; only completed operations expire.
const OperationJournalRetention = 180 * 24 * time.Hour

func (s ApplicationSettings) WithTelemetryDefaults() ApplicationSettings {
	if s.MonitoringCountries == nil {
		s.MonitoringCountries = []string{}
	}
	if s.MonitoringIntervalMinutes == 0 {
		s.MonitoringIntervalMinutes = 30
	}
	defaults := protocol.DefaultAgentSettings().Telemetry
	if s.TelemetryRetentionDays == 0 {
		s.TelemetryRetentionDays = int(defaults.RetentionDays)
	}
	if s.AvailabilityRetentionDays == 0 {
		s.AvailabilityRetentionDays = 30
	}
	if s.TrafficRetentionDays == 0 {
		s.TrafficRetentionDays = 30
	}
	if s.TelemetryIntervalSeconds == 0 {
		s.TelemetryIntervalSeconds = int(defaults.CollectionIntervalSeconds)
	}
	if s.HeartbeatIntervalSeconds == 0 {
		s.HeartbeatIntervalSeconds = int(defaults.HeartbeatIntervalSeconds)
	}
	return s
}

func (r NodeRuntime) HeartbeatFreshness() time.Duration {
	if r.HeartbeatIntervalSeconds >= 5 && r.HeartbeatIntervalSeconds <= 3600 {
		return time.Duration(r.HeartbeatIntervalSeconds) * 3 * time.Second
	}
	return NodeHeartbeatFreshness
}

// OnlineFreshness follows collection cadence, independently of connection health.
func (r NodeRuntime) OnlineFreshness() time.Duration {
	if r.CollectionIntervalSeconds >= 5 && r.CollectionIntervalSeconds <= 3600 {
		return time.Duration(r.CollectionIntervalSeconds) * 3 * time.Second
	}
	return 90 * time.Second
}

func (runtime NodeRuntime) HeartbeatFresh(now time.Time) bool {
	return !runtime.AgentInstallationID.IsZero() && !runtime.LastHeartbeatAt.IsZero() && now.Sub(runtime.LastHeartbeatAt) <= runtime.HeartbeatFreshness()
}
