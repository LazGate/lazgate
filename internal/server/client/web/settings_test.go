package web

import (
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/server/common/model"
	appsettings "laz/internal/server/common/settings"
	store "laz/internal/server/storage"
)

func TestPortalUsesApplicationName(t *testing.T) {
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	settings := appsettings.New(st, model.ApplicationSettings{Name: "Original", TelemetryRetentionDays: 14, AvailabilityRetentionDays: 30, TrafficRetentionDays: 30, TelemetryIntervalSeconds: 30, HeartbeatIntervalSeconds: 20})
	app := New(Config{ApplicationSettings: settings})
	for _, name := range []string{"Original", `New "name" <tag>`} {
		if err := st.SaveApplicationSettings(model.ApplicationSettings{Name: name, TelemetryRetentionDays: 14, AvailabilityRetentionDays: 30, TrafficRetentionDays: 30, TelemetryIntervalSeconds: 30, HeartbeatIntervalSeconds: 20}); err != nil {
			t.Fatal(err)
		}
		response := httptest.NewRecorder()
		app.connectPage(response, httptest.NewRequest("GET", "/client/"+(accesstoken.Token{1}).String(), nil))
		if response.Code != 200 || strings.Contains(response.Body.String(), "__APP_NAME__") {
			t.Fatal(response.Body.String())
		}
		if strings.Contains(response.Body.String(), `<tag>`) {
			t.Fatal("app name was not escaped")
		}
		if name == "Original" && !strings.Contains(response.Body.String(), `data-app-name="Original"`) {
			t.Fatal(response.Body.String())
		}
	}
}
