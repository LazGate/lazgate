package server

import (
	"encoding/json"
	adminsvc "laz/internal/server/admin"
	"laz/internal/server/common/model"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestSystemSummaryAPI(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{WebPrefix: "/admin", SystemInfo: adminsvc.SystemInfo{Version: "test", Backend: "sqlite", StartedAt: time.Now()}}, st)
	handler := srv.Routes()
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, apiTestRequest(http.MethodGet, "/admin/api/v1/system/summary", nil))
	if w.Code != 401 {
		t.Fatalf("unauthenticated: %d", w.Code)
	}
	_, token := createRouteTestAdminSession(t, srv, st, "summary-owner", model.AdminRoleOwner)
	req := apiTestRequest(http.MethodGet, "/admin/api/v1/system/summary", nil)
	req.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: token})
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	var summary adminsvc.SystemSummary
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &summary) != nil {
		t.Fatalf("summary: %d %s", w.Code, w.Body.String())
	}
	if summary.Version != "test" || summary.Backend != "sqlite" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("unexpected summary: %+v", summary)
	}
}
