package web

import (
	"bytes"
	"context"
	"encoding/json"
	cfg "laz/internal/common/protocol/masque/config"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMasqueSettingsValidationQueueAndSecrets(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/data.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	node, err := st.CreateNode(model.Node{Name: "MASQUE", Type: model.NodeTypeNativeMasque})
	if err != nil {
		t.Fatal(err)
	}
	settings := cfg.Defaults()
	raw, _ := json.Marshal(settings)
	c, err := st.CreateMasqueNodeConfig(model.MasqueNodeConfig{NodeID: node.ID, EndpointHost: "vpn.example.com", SettingsJSON: string(raw), ClientCAKeyPEM: "private-ca-secret"})
	if err != nil {
		t.Fatal(err)
	}
	a := &App{store: st, operations: testOperationJournal(t)}
	request := func(method string, input any) *httptest.ResponseRecorder {
		b, _ := json.Marshal(input)
		w := httptest.NewRecorder()
		a.masqueSettings(w, operationTestRequest(httptest.NewRequest(method, "/", bytes.NewReader(b))), node.ID)
		return w
	}
	response := request("GET", nil)
	if response.Code != 200 || strings.Contains(response.Body.String(), "private-ca-secret") || strings.Contains(response.Body.String(), "client_ca") {
		t.Fatal(response.Code, response.Body.String())
	}
	in := masqueSettingsInput{Endpoint: c.EndpointHost, Version: c.ConfigVersionMS, Settings: settings}
	for _, modify := range []func(*masqueSettingsInput){func(v *masqueSettingsInput) { v.Endpoint = "1.2.3.4" }, func(v *masqueSettingsInput) { v.Settings.AuthMode = "both" }, func(v *masqueSettingsInput) { v.Settings.Listeners = nil }} {
		bad := in
		modify(&bad)
		if got := request("PUT", bad); got.Code != 400 {
			t.Fatal(got.Code, got.Body.String())
		}
	}
	bad := in
	bad.Version--
	if got := request("PUT", bad); got.Code != 409 {
		t.Fatal(got.Code)
	}
	in.Settings.AuthMode = cfg.ClientCertificate
	if got := request("PUT", in); got.Code != 202 {
		t.Fatal(got.Code, got.Body.String())
	}
	current, err := st.GetMasqueNodeConfig(node.ID)
	if err != nil || current.SettingsJSON != c.SettingsJSON {
		t.Fatal("published before acknowledgement", err)
	}
	op, err := a.operations.ActiveOperation(context.Background(), node.ID)
	if err != nil || op.Kind != "masque.update" {
		t.Fatal(op, err)
	}
	if got := request("PUT", in); got.Code != 409 {
		t.Fatal("parallel change was accepted", got.Code, got.Body.String())
	}
}
