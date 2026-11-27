package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestManualNodeRegistrationIsRejected(t *testing.T) {
	for _, typ := range []string{"native_amneziawg", "native_hysteria", "amnezia_api"} {
		app := &App{}
		request := httptest.NewRequest(http.MethodPost, "/admin/api/v1/nodes", strings.NewReader(`{"name":"manual","type":"`+typ+`"}`))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		app.nodes(response, request)
		if response.Code != http.StatusMethodNotAllowed {
			t.Fatalf("manual registration returned %d: %s", response.Code, response.Body.String())
		}
	}
}

func TestNodeDetailsLoadsOnlyRequestedSection(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	node, err := st.CreateNode(model.Node{Name: "HY2", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	app := &App{store: st}
	sections := map[string]string{"summary": "", "traffic": "traffic_over_time", "active-users": "usage_users", "online": "online", "downtime": "downtime"}
	for section, field := range sections {
		t.Run(section, func(t *testing.T) {
			response := httptest.NewRecorder()
			app.nodeSubroutes(response, httptest.NewRequest(http.MethodGet, "/api/v1/nodes/"+node.ID.String()+"/"+section, nil))
			if response.Code != http.StatusOK {
				t.Fatalf("%d: %s", response.Code, response.Body.String())
			}
			var payload map[string]json.RawMessage
			if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			for _, key := range []string{"traffic_over_time", "usage_users", "online", "downtime"} {
				_, exists := payload[key]
				if exists != (key == field) {
					t.Fatalf("unexpected field %s for section %s: %s", key, section, response.Body.String())
				}
			}
			if _, exists := payload["totals"]; exists != (section == "summary") {
				t.Fatal("totals must only be returned by summary")
			}
			if section != "summary" && len(payload) != 1 {
				t.Fatalf("extra fields in section response: %s", response.Body.String())
			}
			for _, key := range []string{"instance", "installation", "amnezia_settings", "generated"} {
				if _, exists := payload[key]; exists {
					t.Fatalf("unnecessary field %s", key)
				}
			}
		})
	}
}

func TestNodeDetailsDoNotExposeAmneziaSettings(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/test.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	node, err := st.CreateNode(model.Node{Name: "AWG", Type: model.NodeTypeNativeAmneziaWG})
	if err != nil {
		t.Fatal(err)
	}
	config := model.AmneziaWGNodeConfig{NodeID: node.ID, EndpointHost: "vpn.example.com", EndpointPort: 51820, ListenPort: 51820, ServerIPv4: "10.8.1.1", ClientIPv4CIDR: "10.8.1.0/24", MTU: 1280, JC: 5, DNS: "1.1.1.1", ServerPrivateKey: "secret-server-private", ServerPublicKey: "server-public", HeaderProtectionKey: "secret-header-key"}
	config.JMin, config.JMax = 48, 272
	config.S1, config.S2, config.S3, config.S4 = 124, 16, 23, 20
	config.H1, config.H2, config.H3, config.H4 = "1", "2", "3", "4"
	if _, err := st.CreateAmneziaWGNodeConfig(config); err != nil {
		t.Fatal(err)
	}
	app := &App{store: st}
	response := httptest.NewRecorder()
	app.nodeDetails(response, httptest.NewRequest(http.MethodGet, "/admin/api/v1/nodes/"+node.ID.String(), nil), node.ID)
	if response.Code != http.StatusOK {
		t.Fatalf("%d: %s", response.Code, response.Body.String())
	}
	for _, secret := range []string{config.ServerPrivateKey, config.HeaderProtectionKey, "server_private_key", `"header_protection_key":`} {
		if strings.Contains(response.Body.String(), secret) {
			t.Fatalf("secret leaked: %s", secret)
		}
	}
	var payload map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if _, exists := payload["amnezia_settings"]; exists {
		t.Fatal("settings included in summary")
	}
	after, err := st.GetAmneziaWGNodeConfig(node.ID)
	if err != nil || after.ServerPrivateKey != config.ServerPrivateKey || after.HeaderProtectionKey != config.HeaderProtectionKey {
		t.Fatal("reading settings changed keys")
	}
}
