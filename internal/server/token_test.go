package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestTokenScopesAreStableAndSeparated(t *testing.T) {
	st := newRouteTestStore(t)
	user, err := st.CreateUser(model.User{Username: "qwerty", DisplayName: "Qwerty"})
	if err != nil {
		t.Fatal(err)
	}
	node, err := st.CreateNode(model.Node{Name: "Amsterdam", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{
		Connection:        model.Connection{UserID: user.ID, NodeID: node.ID, Name: "Phone", Protocol: model.ProtocolHysteria2},
		Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "secret", PasswordHash: "secret-hash"},
	})
	if err != nil {
		t.Fatal(err)
	}
	connection := bundle.Connection
	const key = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	protected, err := store.WrapSecrets(st, key)
	if err != nil {
		t.Fatal(err)
	}
	if err = protected.InitializeSubscriptionCodes(); err != nil {
		t.Fatal(err)
	}
	srv := newTestServer(t, Config{PublicBaseURL: "https://net.example", WebPrefix: "/admin", SecretKey: key}, protected)

	portal1 := postScopedToken(t, srv, map[string]any{"scope": "portal", "user_id": user.ID})
	portal2 := postScopedToken(t, srv, map[string]any{"scope": "portal", "user_id": user.ID})
	if portal1.Token == "" || portal1.Token != portal2.Token || portal1.ConfigPage != "https://client.net.example/"+portal1.Token || portal1.Subscription != "" {
		t.Fatalf("unexpected portal token responses: first=%+v second=%+v", portal1, portal2)
	}
	portals, err := st.ListUserPortalTokens()
	if err != nil {
		t.Fatal(err)
	}
	subscriptions, err := st.ListConnectionSubscriptionTokens()
	if err != nil {
		t.Fatal(err)
	}
	if len(portals) != 1 || len(subscriptions) != 1 {
		t.Fatalf("unexpected token counts after portal issue: portal=%d subscription=%d", len(portals), len(subscriptions))
	}

	grant1, err := protected.ReusableConnectionSubscriptionToken(connection.ID, time.Now())
	sub1 := grant1.Token
	if err != nil {
		t.Fatal(err)
	}
	grant2, err := protected.ReusableConnectionSubscriptionToken(connection.ID, time.Now())
	sub2 := grant2.Token
	if err != nil {
		t.Fatal(err)
	}
	if sub1.IsZero() || sub1 != sub2 {
		t.Fatalf("unexpected subscription responses: first=%+v second=%+v", sub1, sub2)
	}
	if sub1.String() == portal1.Token {
		t.Fatal("portal and subscription scopes reused the same token")
	}
	portals, err = st.ListUserPortalTokens()
	if err != nil {
		t.Fatal(err)
	}
	subscriptions, err = st.ListConnectionSubscriptionTokens()
	if err != nil {
		t.Fatal(err)
	}
	if len(portals) != 1 || len(subscriptions) != 1 {
		t.Fatalf("unexpected final token counts: portal=%d subscription=%d", len(portals), len(subscriptions))
	}
}

func postScopedToken(t *testing.T, srv *Server, input map[string]any) tokenResponse {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	req := apiTestRequest(http.MethodPost, "/admin/api/v1/tokens", bytes.NewReader(raw))
	req.Host = "admin.net.example"
	session, rawSession := createRouteTestAdminSession(t, srv, nil, "token-owner", model.AdminRoleOwner)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(session.ID))
	req.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: rawSession})
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)
	if rr.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rr.Code, rr.Body.String())
	}
	var out tokenResponse
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

type tokenResponse struct {
	Token        string `json:"token"`
	Subscription string `json:"subscription"`
	ConfigPage   string `json:"config_page"`
}
