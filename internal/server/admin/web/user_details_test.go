package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestUserDetailsSectionsAreScoped(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/main.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.CreateUser(model.User{Username: "test", DisplayName: "Test"})
	if err != nil {
		t.Fatal(err)
	}
	node, err := st.CreateNode(model.Node{Name: "Server", Type: model.NodeTypeNativeHy2, Region: "NL"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.CreateConnectionBundle(model.ConnectionBundle{Connection: model.Connection{UserID: user.ID, NodeID: node.ID, Name: "Phone", Protocol: model.ProtocolHysteria2}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "secret", PasswordHash: "hash"}, Configs: []model.IssuedConfig{{Kind: model.ConfigHy2URI, Name: "Phone", Config: "test-config"}}})
	if err != nil {
		t.Fatal(err)
	}
	app := &App{store: st}
	t.Run("compact user list", func(t *testing.T) {
		w := httptest.NewRecorder()
		app.usersHandler(w, httptest.NewRequest(http.MethodGet, "/api/v1/users?include=list", nil))
		if w.Code != http.StatusOK {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		var payload struct {
			Items []map[string]json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
			t.Fatal(err)
		}
		if len(payload.Items) != 1 || len(payload.Items[0]) != 9 {
			t.Fatalf("unexpected list fields: %s", w.Body.String())
		}
		for _, key := range []string{"id", "name", "access", "created_at", "connection_names", "connection_count", "traffic_today_bytes", "traffic_all_time_bytes"} {
			if payload.Items[0][key] == nil {
				t.Fatalf("missing %s", key)
			}
		}
	})
	for section, fields := range map[string][]string{
		"overview":    {"user", "online", "active_connections", "last_seen_ms", "totals"},
		"traffic":     {"traffic_over_time"},
		"connections": {"connections"},
	} {
		t.Run(section, func(t *testing.T) {
			w := httptest.NewRecorder()
			app.userSubroutes(w, httptest.NewRequest(http.MethodGet, "/api/v1/users/"+user.ID.String()+"/"+section, nil))
			if w.Code != http.StatusOK {
				t.Fatalf("%d %s", w.Code, w.Body.String())
			}
			var payload map[string]json.RawMessage
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			if len(payload) != len(fields) {
				t.Fatalf("extra data: %s", w.Body.String())
			}
			for _, field := range fields {
				if payload[field] == nil {
					t.Fatalf("missing %s", field)
				}
			}
			if section == "connections" {
				var rows []map[string]json.RawMessage
				if err := json.Unmarshal(payload["connections"], &rows); err != nil {
					t.Fatal(err)
				}
				if len(rows) != 1 || len(rows[0]) != 8 {
					t.Fatalf("unexpected connection fields: %s", payload["connections"])
				}
				for _, key := range []string{"id", "name", "node_id", "node_name", "protocol", "access", "pending", "sessions"} {
					if rows[0][key] == nil {
						t.Fatalf("missing %s", key)
					}
				}
			}
		})
	}
}
