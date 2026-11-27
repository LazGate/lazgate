package server

import (
	"encoding/json"
	"laz/internal/server/common/model"
	"laz/internal/server/common/tasks"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTasksAPI(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{WebPrefix: "/admin"}, st)
	srv.tasks = tasks.New()
	srv.tasks.Begin(tasks.Aggregation)
	h := srv.Routes()
	path := "/admin/api/v1/system/tasks"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, apiTestRequest("GET", path, nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	_, token := createRouteTestAdminSession(t, srv, st, "tasks-viewer", model.AdminRoleViewer)
	r := apiTestRequest("GET", path, nil)
	r.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: token})
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var page struct {
		Items []tasks.Task `json:"items"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 10 {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if page.Items[0].State != "running" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(page)
	}
}
