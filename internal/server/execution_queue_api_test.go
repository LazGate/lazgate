package server

import (
	"context"
	"encoding/json"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExecutionQueueAPI(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{WebPrefix: "/admin"}, st)
	m := operations.NewAuthRefreshMessage(operations.AuthRefreshPayload{})
	if err := srv.transport.Enqueue(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	h := srv.Routes()
	path := "/admin/api/v1/system/queue"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, apiTestRequest("GET", path, nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	_, token := createRouteTestAdminSession(t, srv, st, "queue-viewer", model.AdminRoleViewer)
	call := func(path string) *httptest.ResponseRecorder {
		r := apiTestRequest("GET", path, nil)
		r.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: token})
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	w = call(path)
	var page struct {
		Items   []operations.ExecutionTask `json:"items"`
		HasMore bool                       `json:"has_more"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || page.HasMore {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if page.Items[0].Attempts != 0 || page.Items[0].State != operations.ExecutionWaiting || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(page)
	}
	for _, query := range []string{"?offset=-1", "?offset=100001", "?offset=x"} {
		if w = call(path + query); w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
}
