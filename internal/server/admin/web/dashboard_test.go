package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	dashboardsvc "laz/internal/server/admin"
	store "laz/internal/server/storage"
)

func TestDashboardSectionResponseFields(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	app := &App{webPrefix: "/admin", dashboard: dashboardsvc.NewDashboard(st)}
	for section, field := range map[string]string{"summary": "summary", "traffic": "traffic_over_time", "traffic-servers": "node_traffic_series", "servers": "nodes", "downtime": "downtime", "top": "top_users_by_traffic", "online": "online_users"} {
		t.Run(section, func(t *testing.T) {
			response := httptest.NewRecorder()
			app.dashboardHandler(response, httptest.NewRequest(http.MethodGet, "/admin/api/v1/dashboard/"+section, nil))
			if response.Code != http.StatusOK {
				t.Fatalf("%d: %s", response.Code, response.Body.String())
			}
			var payload map[string]json.RawMessage
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			fields := 2
			if section == "traffic" {
				fields = 3
				if payload["transit_over_time"] == nil {
					t.Fatal("missing transit series")
				}
			}
			if len(payload) != fields || payload["range"] == nil || payload[field] == nil {
				t.Fatalf("unexpected response: %s", response.Body.String())
			}
		})
	}
}
