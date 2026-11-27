package server

import (
	"context"
	"encoding/json"
	"laz/internal/server/common/model"
	"laz/internal/server/common/problems"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestProblemsAPI(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{WebPrefix: "/admin"}, st)
	handler := srv.Routes()
	ctx := context.Background()
	if err := srv.problems.ReportProblem(ctx, problems.Observation{Key: "task:test", Kind: problems.Background, Subject: "test", Detail: "disk full"}); err != nil {
		t.Fatal(err)
	}
	items, _, err := srv.problems.ListProblems(ctx, "", 0)
	if err != nil || len(items) != 1 {
		t.Fatal(err)
	}
	endpoint := "/admin/api/v1/system/problems"
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, apiTestRequest("GET", endpoint, nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	for _, role := range []model.AdminRole{model.AdminRoleViewer, model.AdminRoleAdmin} {
		session, token := createRouteTestAdminSession(t, srv, st, "problem-"+string(role), role)
		call := func(method, path string, csrf bool) *httptest.ResponseRecorder {
			r := apiTestRequest(method, path, nil)
			r.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: token})
			if csrf {
				r.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(session.ID))
			}
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, r)
			return w
		}
		w = call("GET", endpoint, false)
		var page struct {
			Items []problems.Problem `json:"items"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 {
			t.Fatalf("list: %d %s", w.Code, w.Body.String())
		}
		closePath := endpoint + "/" + items[0].ID.String() + "/close"
		if w = call("POST", closePath, false); w.Code != 403 {
			t.Fatalf("CSRF: %d", w.Code)
		}
		w = call("POST", closePath, true)
		if role == model.AdminRoleViewer && w.Code != 403 || role == model.AdminRoleAdmin && w.Code != 200 {
			t.Fatalf("close %s: %d %s", role, w.Code, w.Body.String())
		}
	}
	items, _, _ = srv.problems.ListProblems(ctx, problems.Closed, 0)
	if len(items) != 1 || items[0].ClosedBy != "problem-admin" {
		t.Fatalf("closure: %+v", items)
	}
}
