package model

type ApplicationSettings struct {
	MonitoringCountries       []string `json:"monitoring_countries"`
	MonitoringIntervalMinutes int      `json:"monitoring_interval_minutes"`
	Name                      string   `json:"name"`
	BlankPageHTML             string   `json:"blank_page_html"`
	TelemetryRetentionDays    int      `json:"telemetry_retention_days"`
	AvailabilityRetentionDays int      `json:"availability_retention_days"`
	TrafficRetentionDays      int      `json:"traffic_retention_days"`
	TelemetryIntervalSeconds  int      `json:"telemetry_interval_seconds"`
	HeartbeatIntervalSeconds  int      `json:"heartbeat_interval_seconds"`
}
