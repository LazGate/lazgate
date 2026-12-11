package web

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	admin "laz/internal/server/admin"
	"laz/internal/server/agent/operations"
)

func TestReadAttemptConfiguration(t *testing.T) {
	id, attempt := util.New(), util.New()
	op := operations.Operation{ID: id, Kind: "masque.install", State: "done", Attempts: []operations.OperationAttempt{{ID: attempt, Configuration: &operations.Configuration{Version: 1, Name: "deleted-node"}}}}
	app := &App{operations: &continuationJournal{op: op}, webPrefix: "/admin"}
	router := chi.NewRouter()
	router.With(app.permissionGuard).Get("/admin/api/v1/nodes/operations/{id}", app.getNodeOperation)
	for _, tc := range []struct {
		read    bool
		attempt util.UUID
		status  int
	}{{false, attempt, 403}, {true, attempt, 200}, {true, util.New(), 404}} {
		req := httptest.NewRequest("GET", "/admin/api/v1/nodes/operations/"+id.String()+"?attempt_id="+tc.attempt.String(), nil)
		if tc.read {
			req = req.WithContext(admin.WithPrincipal(req.Context(), admin.Principal{Permissions: []admin.Permission{admin.PermissionAdminRead}}))
		}
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req)
		if res.Code != tc.status || (tc.status == 200) != strings.Contains(res.Body.String(), "deleted-node") {
			t.Fatal(res.Code, res.Body.String())
		}
	}
}
