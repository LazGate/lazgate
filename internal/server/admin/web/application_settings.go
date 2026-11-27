package web

import (
	"net/http"

	adminsvc "laz/internal/server/admin"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

func (a *App) applicationSettingsHandler(w http.ResponseWriter, r *http.Request) {
	if a.applicationSettings == nil {
		httpx.Error(w, 503, "application settings unavailable")
		return
	}
	switch r.Method {
	case http.MethodGet:
		value, err := a.applicationSettings.Get()
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		httpx.JSON(w, 200, map[string]any{"settings": value, "deployment": map[string]any{"public_url": a.publicBaseURL, "admin_path": a.webPrefix, "agent_address": a.agentGRPCTarget, "timezone": a.timezoneLocation().String()}})
	case http.MethodPut:
		var value model.ApplicationSettings
		if !httpx.Decode(w, r, &value) {
			return
		}
		if err := adminsvc.ValidateSettings(value); err != nil {
			httpx.ValidationError(w, err)
			return
		}
		if err := adminsvc.SaveSettings(a.store, value); err != nil {
			httpx.StoreError(w, err)
			return
		}
		a.recordAudit(r, auditsvc.Event{Action: "application.settings.update", EntityType: "application", Details: map[string]any{"application": "lazgate", "name": value.Name, "telemetry_retention_days": value.TelemetryRetentionDays, "availability_retention_days": value.AvailabilityRetentionDays, "traffic_retention_days": value.TrafficRetentionDays, "telemetry_interval_seconds": value.TelemetryIntervalSeconds, "heartbeat_interval_seconds": value.HeartbeatIntervalSeconds, "custom_blank_page": value.BlankPageHTML != ""}})
		httpx.JSON(w, 200, map[string]any{"status": "ok"})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
