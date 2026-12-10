package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	admin "laz/internal/server/admin"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/storageerrors"
)

type outputJournal struct {
	operations.OperationJournal
	operation, action util.UUID
	content           string
	calls             int
}

func (s *outputJournal) WriteActionOutput(_ context.Context, operation, action util.UUID, out io.Writer) error {
	s.calls++
	if operation != s.operation || action != s.action {
		return storageerrors.ErrNotFound
	}
	_, err := io.WriteString(out, s.content)
	return err
}
func TestFullOutputDownloadUsesJournalPermissionsAndChecksActionOwnership(t *testing.T) {
	store := &outputJournal{operation: util.New(), action: util.New(), content: strings.Repeat("masked diagnostic\n", 2000)}
	app := &App{operations: store, webPrefix: "/admin"}
	router := chi.NewRouter()
	router.With(app.permissionGuard).Get("/admin/api/v1/nodes/operations/{id}/actions/{action}/output", app.downloadOperationOutput)
	for _, tc := range []struct {
		view      bool
		owner     bool
		operation string
		status    int
	}{{false, false, store.operation.String(), 403}, {false, true, store.operation.String(), 200}, {true, false, store.operation.String(), 403}, {true, true, store.operation.String(), 200}, {true, true, util.New().String(), 404}, {false, true, "bad", 400}} {
		request := httptest.NewRequest("GET", "/admin/api/v1/nodes/operations/"+tc.operation+"/actions/"+store.action.String()+"/output", nil)
		if tc.view {
			request.URL.RawQuery = "view=1"
		}
		if tc.owner {
			request = request.WithContext(admin.WithPrincipal(request.Context(), admin.Principal{Role: admin.RoleOwner, Permissions: admin.PermissionsForRole(admin.RoleOwner)}))
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != tc.status {
			t.Fatalf("status %d expected %d", response.Code, tc.status)
		}
		wantDisposition := "attachment"
		if tc.view {
			wantDisposition = "inline"
		}
		if tc.status == http.StatusOK && (response.Body.String() != store.content || !strings.HasPrefix(response.Header().Get("Content-Disposition"), wantDisposition+";") || response.Header().Get("Content-Type") != "text/plain; charset=utf-8" || response.Header().Get("X-Content-Type-Options") != "nosniff") {
			t.Fatal("incorrect log content or response headers")
		}
	}
	if store.calls != 3 {
		t.Fatalf("unauthorized/malformed request reached storage: %d", store.calls)
	}
}
