package web

import (
	"context"
	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	admin "laz/internal/server/admin"
	"laz/internal/server/agent/operations"
	"net/http/httptest"
	"strings"
	"testing"
)

type continuationJournal struct {
	operations.OperationJournal
	op     operations.Operation
	called bool
}

func (s *continuationJournal) GetOperation(context.Context, util.UUID) (operations.Operation, error) {
	return s.op, nil
}
func (s *continuationJournal) ContinueOperation(context.Context, util.UUID, util.UUID, util.UUID) error {
	s.called = true
	return nil
}
func TestContinuationAuthorizationAndExpectedAttempt(t *testing.T) {
	id, attempt := util.New(), util.New()
	for _, tc := range []struct {
		name, kind, body string
		permissions      []admin.Permission
		want             int
	}{
		{"no write", "hysteria2.install", `{}`, nil, 403},
		{"release needs settings permission", "release.vps", `{}`, []admin.Permission{admin.PermissionNodesWrite}, 403},
		{"stale attempt", "hysteria2.install", `{"attempt_id":"` + util.New().String() + `"}`, []admin.Permission{admin.PermissionNodesWrite}, 409},
		{"missing attempt", "hysteria2.install", `{}`, []admin.Permission{admin.PermissionNodesWrite}, 409},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st := &continuationJournal{op: operations.Operation{ID: id, Kind: tc.kind, AttemptID: attempt}}
			a := &App{operations: st}
			r := httptest.NewRequest("POST", "/nodes/operations/"+id.String()+"/continue", strings.NewReader(tc.body))
			route := chi.NewRouteContext()
			route.URLParams.Add("id", id.String())
			ctx := context.WithValue(r.Context(), chi.RouteCtxKey, route)
			ctx = admin.WithPrincipal(ctx, admin.Principal{IdentityID: util.New(), Permissions: tc.permissions})
			w := httptest.NewRecorder()
			a.continueOperation(w, r.WithContext(ctx))
			if w.Code != tc.want || st.called {
				t.Fatalf("status=%d called=%v body=%s", w.Code, st.called, w.Body.String())
			}
		})
	}
}
