package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestUserAPIContract(t *testing.T) {
	st := newRouteTestStore(t)
	const key = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	protected, err := store.WrapSecrets(st, key)
	if err != nil {
		t.Fatal(err)
	}
	srv := newTestServer(t, Config{WebPrefix: "/admin", SecretKey: key}, protected)
	session, token := createRouteTestAdminSession(t, srv, st, "owner", model.AdminRoleOwner)
	request := func(method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := apiTestRequest(method, "/admin/api/v1"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(session.ID))
		r.AddCookie(&http.Cookie{Name: "laz_admin_session", Value: token})
		w := httptest.NewRecorder()
		srv.Routes().ServeHTTP(w, r)
		return w
	}
	w := request(http.MethodPost, "/enrollments", `{"username":"test-user","display_name":"Test User","connection_name":"phone","policy_ids":[],"node_ids":[]}`)
	if w.Code != http.StatusCreated {
		t.Fatalf("create user: %d %s", w.Code, w.Body.String())
	}
	var enrollment struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &enrollment); err != nil || enrollment.User.ID == "" {
		t.Fatalf("invalid user response: %s", w.Body.String())
	}
	user := enrollment.User
	id, err := util.Parse(user.ID)
	if err != nil || id.String() != user.ID {
		t.Fatalf("user ID is not a canonical UUID: %q", user.ID)
	}
	w = request(http.MethodGet, "/users/"+user.ID+"/summary", "")
	var summary map[string]json.RawMessage
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &summary) != nil || summary["user"] == nil {
		t.Fatalf("invalid user summary contract: %d %s", w.Code, w.Body.String())
	}
	w = request(http.MethodPost, "/tokens", `{"scope":"portal","user_id":"`+user.ID+`"}`)
	if w.Code != http.StatusCreated || !strings.Contains(w.Body.String(), `"user_id"`) {
		t.Fatalf("invalid portal token contract: %d %s", w.Code, w.Body.String())
	}
	for _, invalid := range []string{"not-a-uuid", "00000000-0000-0000-0000-000000000000", strings.ReplaceAll(user.ID, "-", "")} {
		if w := request(http.MethodGet, "/users/"+invalid+"/summary", ""); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid path UUID %q: %d %s", invalid, w.Code, w.Body.String())
		}
		body, err := json.Marshal(map[string]string{"scope": "portal", "user_id": invalid})
		if err != nil {
			t.Fatal(err)
		}
		if w := request(http.MethodPost, "/tokens", string(body)); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid JSON UUID %q: %d %s", invalid, w.Code, w.Body.String())
		}
	}
}
