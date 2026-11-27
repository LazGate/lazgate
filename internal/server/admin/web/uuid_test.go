package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
)

func TestMalformedHTTPIdentifiers(t *testing.T) {
	app := &App{webPrefix: "/admin"}
	for _, raw := range []string{"bad", "00000000-0000-0000-0000-000000000000", "10000000000040008000000000000001"} {
		for _, tc := range []struct {
			path    string
			handler http.HandlerFunc
		}{
			{"/users/" + raw + "/summary", app.userSubroutes},
			{"/nodes/" + raw + "/summary", app.nodeSubroutes},
			{"/connections/" + raw + "/hold", app.accessSubroutes},
			{"/access-policies/" + raw, app.accessPolicies},
			{"/audit-logs/" + raw, app.auditLogs},
			{"/audit-logs?entity_id=" + raw, app.auditLogs},
			{"/audit-logs?before_id=" + raw, app.auditLogs},
			{"/operations?node_id=" + raw, app.listNodeOperations},
		} {
			w := httptest.NewRecorder()
			tc.handler(w, httptest.NewRequest("GET", "/admin/api/v1"+tc.path, nil))
			if w.Code != 400 {
				t.Fatalf("%s: %d", tc.path, w.Code)
			}
		}
	}
	for _, handler := range []http.HandlerFunc{app.getNodeOperation, app.getOperationDraft, app.retryOperationRollback} {
		router := chi.NewRouter()
		router.Get("/operations/{id}", handler)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequest("GET", "/operations/bad", nil))
		if w.Code != 400 {
			t.Fatalf("operation ID: %d", w.Code)
		}
	}
}

func TestAccessPolicyRejectsInvalidUUIDLists(t *testing.T) {
	app := &App{webPrefix: "/admin"}
	for _, body := range []string{`{"allowed_node_ids":["bad"]}`, `{"user_ids":["bad"]}`, `{"allowed_node_ids":[null]}`, `{"user_ids":[null]}`} {
		w := httptest.NewRecorder()
		app.accessPolicies(w, httptest.NewRequest("POST", "/admin/api/v1/access-policies", strings.NewReader(body)))
		if w.Code != 400 {
			t.Fatalf("%s: %d", body, w.Code)
		}
	}
}
