package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"laz/internal/common/util"
	adminauth "laz/internal/server/admin"
	"laz/internal/server/common/access"
	"laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestAccessPolicyHTTPAndEffectivePolicy(t *testing.T) {
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "policy.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.CreateUser(model.User{Username: "policy-test"})
	if err != nil {
		t.Fatal(err)
	}
	node, err := st.CreateNode(model.Node{Name: "test", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	a := &App{store: st, webPrefix: "/admin", audit: audit.New(st)}
	service := access.New(st)
	input := map[string]any{"name": "Test policy", "allowed_node_ids": []util.UUID{node.ID, node.ID}, "user_ids": []util.UUID{user.ID, user.ID}, "connection_limit": 2}
	call := func(method, path string) *httptest.ResponseRecorder {
		t.Helper()
		raw, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(method, "/admin/api/v1/access-policies"+path, strings.NewReader(string(raw)))
		request = request.WithContext(adminauth.WithPrincipal(request.Context(), adminauth.Principal{Name: "owner"}))
		result := httptest.NewRecorder()
		a.accessPolicies(result, request)
		return result
	}
	created := call("POST", "")
	if created.Code != 200 {
		t.Fatal(created.Body.String())
	}
	var result struct {
		ID util.UUID `json:"id"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	effective := service.EffectivePolicy(user.ID)
	if effective.ConnectionLimit != 2 || len(effective.AllowedNodeIDs) != 1 || effective.AllowedNodeIDs[0] != node.ID {
		t.Fatalf("policy not applied: %+v", effective)
	}
	input["connection_limit"] = 0
	if response := call("PUT", "/"+result.ID.String()); response.Code != 200 {
		t.Fatal(response.Body.String())
	}
	if service.EffectivePolicy(user.ID).ConnectionLimit != 0 {
		t.Fatal("zero limit not applied")
	}
	if response := call("DELETE", "/"+result.ID.String()); response.Code != 200 {
		t.Fatal(response.Body.String())
	}
	if policy := service.EffectivePolicy(user.ID); len(policy.AllowedNodeIDs) != 0 || policy.ConnectionLimit != 0 {
		t.Fatalf("deleted policy still effective: %+v", policy)
	}
	logs, err := st.QueryAuditLogs(model.AuditQuery{Actor: "owner", EntityID: result.ID})
	if err != nil || len(logs) != 3 {
		t.Fatalf("audit=%+v error=%v", logs, err)
	}
}

func TestAdministrationPermissions(t *testing.T) {
	a := &App{webPrefix: "/admin"}
	for _, tc := range []struct {
		method, path string
		permission   adminauth.Permission
	}{
		{"PUT", "application-settings", adminauth.PermissionSettingsWrite},
		{"POST", "access-policies", adminauth.PermissionUsersWrite},
		{"DELETE", "access-policies/id", adminauth.PermissionUsersWrite},
		{"GET", "audit-logs", adminauth.PermissionAuditRead},
		{"GET", "audit-logs/id", adminauth.PermissionAuditRead},
	} {
		if got := a.permissionForRequest(httptest.NewRequest(tc.method, "/admin/api/v1/"+tc.path, nil)); got != tc.permission {
			t.Fatalf("%s: %s", tc.path, got)
		}
	}
	for _, role := range []adminauth.Role{adminauth.RoleOwner, adminauth.RoleAdmin, adminauth.RoleViewer} {
		principal := adminauth.Principal{Role: role, Permissions: adminauth.PermissionsForRole(role)}
		req := httptest.NewRequest(http.MethodPut, "/admin/api/v1/application-settings", nil)
		req = req.WithContext(adminauth.WithPrincipal(req.Context(), principal))
		recorder := httptest.NewRecorder()
		a.permissionGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })).ServeHTTP(recorder, req)
		want := 403
		if role == adminauth.RoleOwner {
			want = 204
		}
		if recorder.Code != want {
			t.Fatalf("role %s: %d", role, recorder.Code)
		}
	}
}

func TestUserPolicyEndpoints(t *testing.T) {
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "assignments.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.CreateUser(model.User{Username: "test"})
	if err != nil {
		t.Fatal(err)
	}
	tag, err := st.SaveAccessPolicy(model.PolicyTag{Name: "Access", ConnectionLimit: 3}, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := &App{store: st, webPrefix: "/admin", audit: audit.New(st)}
	request := httptest.NewRequest("PUT", "/admin/api/v1/users/"+user.ID.String()+"/policies", strings.NewReader(`{"policy_ids":["`+tag.ID.String()+`"]}`))
	response := httptest.NewRecorder()
	a.userPolicies(response, request, user.ID)
	if response.Code != 200 {
		t.Fatal(response.Body.String())
	}
	response = httptest.NewRecorder()
	a.userPolicies(response, httptest.NewRequest("GET", "/", nil), user.ID)
	if response.Code != 200 || !strings.Contains(response.Body.String(), "Access") {
		t.Fatal(response.Body.String())
	}
	response = httptest.NewRecorder()
	a.accessPolicies(response, httptest.NewRequest("GET", "/admin/api/v1/access-policies/"+tag.ID.String(), nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), `"connection_limit":3`) || strings.Contains(response.Body.String(), "user_ids") {
		t.Fatal(response.Body.String())
	}
	response = httptest.NewRecorder()
	a.userPolicies(response, httptest.NewRequest("PUT", "/", strings.NewReader(`{}`)), user.ID)
	if response.Code != 400 {
		t.Fatal("missing list accepted")
	}
	if len(st.ListUserPolicyTags(user.ID)) != 1 {
		t.Fatal("missing list cleared assignments")
	}
}

func TestAuditListIsCompactAndDetailIsSeparate(t *testing.T) {
	st, err := store.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var entry model.AuditLog
	for i := 0; i < 51; i++ {
		entry, err = st.CreateAuditLog(model.AuditLog{Actor: "owner", Action: "test", EntityType: "node", EntityID: util.MustParse("10000000-0000-4000-8000-000000000001"), Details: `{"value":"detail-only"}`})
		if err != nil {
			t.Fatal(err)
		}
	}
	a := &App{store: st, webPrefix: "/admin"}
	response := httptest.NewRecorder()
	a.auditLogs(response, httptest.NewRequest("GET", "/admin/api/v1/audit-logs", nil))
	if response.Code != 200 || strings.Contains(response.Body.String(), "detail-only") {
		t.Fatal(response.Body.String())
	}
	var page struct {
		Items []json.RawMessage `json:"items"`
		More  bool              `json:"has_more"`
		Next  map[string]string `json:"next"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 50 || !page.More || page.Next["before_id"] == "" {
		t.Fatalf("bad pagination: %+v", page)
	}
	response = httptest.NewRecorder()
	a.auditLogs(response, httptest.NewRequest("GET", "/admin/api/v1/audit-logs/"+entry.ID.String(), nil))
	if response.Code != 200 || !strings.Contains(response.Body.String(), "detail-only") {
		t.Fatal(response.Body.String())
	}
	response = httptest.NewRecorder()
	a.auditLogs(response, httptest.NewRequest("GET", "/admin/api/v1/audit-logs?before_id=broken", nil))
	if response.Code != 400 {
		t.Fatal(response.Code)
	}
}
