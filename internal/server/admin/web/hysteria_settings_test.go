package web

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	hy2config "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	adminauth "laz/internal/server/admin"
	hysteriasettings "laz/internal/server/agent/hysteria/settings"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
	transportdb "laz/internal/server/storage/transport"
)

func TestHysteriaSettingsQueueKeepsCurrentProfilesUntilAcknowledgement(t *testing.T) {
	raw, err := store.OpenSQLite(t.TempDir() + "/db")
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := store.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	node, err := st.CreateNode(model.Node{Name: "H2", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	settings := hy2config.Defaults()
	settings.Obfs.Type = "salamander"
	settings.Obfs.Password = "secret-obfs"
	settings.ListenPort = 443
	encoded, _ := json.Marshal(settings)
	c, err := st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: "h2.example.com", EndpointPort: 18443, SettingsJSON: string(encoded), ObfsEnabled: true, ObfsType: "salamander", ObfsPassword: settings.Obfs.Password})
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(model.User{Username: "user", DisplayName: "User"})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{Connection: model.Connection{UserID: user.ID, NodeID: node.ID, Name: "Phone", Protocol: model.ProtocolHysteria2}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "connection-secret", PasswordHash: "hash"}, Configs: []model.IssuedConfig{{Kind: model.ConfigHy2URI, Name: "Phone H2", Config: "old"}}})
	if err != nil {
		t.Fatal(err)
	}
	a := &App{store: st, operations: testOperationJournal(t)}
	request := func(method string, body any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(body)
		w := httptest.NewRecorder()
		a.hysteriaSettings(w, operationTestRequest(httptest.NewRequest(method, "/", bytes.NewReader(b))), node.ID)
		return w
	}
	get := request("GET", nil)
	if get.Code != 200 || strings.Contains(get.Body.String(), "secret-obfs") {
		t.Fatalf("%d %s", get.Code, get.Body.String())
	}
	var view hysteriasettings.View
	if err = json.Unmarshal(get.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	view.Settings.BlockedCountries = []string{"FI"}
	view.Settings.QUIC.MaxIdleTimeout = "20s"
	result := request("PUT", view.Input)
	if result.Code != 202 {
		t.Fatalf("%d %s", result.Code, result.Body.String())
	}
	if strings.Contains(result.Body.String(), "connection-secret") {
		t.Fatal("connection secret leaked")
	}
	configs, err := st.ListIssuedConfigs()
	if err != nil {
		t.Fatal(err)
	}
	if len(configs) != 1 || configs[0].ConnectionID != bundle.Connection.ID || configs[0].Config != "old" {
		t.Fatal("client profile was changed before acknowledgement")
	}
	current, err := st.GetHysteria2NodeConfig(node.ID)
	if err != nil || current.ConfigVersionMS != c.ConfigVersionMS || current.SettingsJSON != c.SettingsJSON {
		t.Fatal("active settings were changed before acknowledgement")
	}
	if _, err := a.operations.ActiveOperation(context.Background(), node.ID); err != nil {
		t.Fatal(err)
	}
	if w := request("PUT", view.Input); w.Code != 409 {
		t.Fatal("parallel update accepted")
	}
	view.Settings.QUIC.MaxIdleTimeout = "0s"
	if w := request("PUT", view.Input); w.Code != 400 {
		t.Fatalf("invalid config accepted: %d %s", w.Code, w.Body.String())
	}
	w := httptest.NewRecorder()
	a.createNodeCommand(w, httptest.NewRequest("POST", "/", strings.NewReader(`{"type":"RestartVPN"}`)), node.ID)
	if w.Code != 409 {
		t.Fatalf("manual command was not blocked: %d %s", w.Code, w.Body.String())
	}
}

func testOperationJournal(t *testing.T) *transportdb.Store {
	t.Helper()
	transport, err := queue.OpenSQLite(t.TempDir() + "/transport")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = transport.Close() })
	journal, err := transportdb.New(transport, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	return journal
}

func operationTestRequest(r *http.Request) *http.Request {
	principal := adminauth.Principal{IdentityID: util.MustParse("10000000-0000-4000-8000-000000000001"), Name: "owner", Role: adminauth.RoleOwner}
	return r.WithContext(adminauth.WithPrincipal(r.Context(), principal))
}
