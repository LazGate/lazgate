package server

import (
	"laz/internal/server/common/model"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAvailabilityAPIAuthAndPermissions(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{WebPrefix: "/admin"}, st)
	srv.ConfigureApplicationSettings()
	h := srv.Routes()
	path := "/admin/api/v1/system/availability"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, apiTestRequest("GET", path, nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	for _, role := range []model.AdminRole{model.AdminRoleViewer, model.AdminRoleOwner} {
		session, token := createRouteTestAdminSession(t, srv, st, "monitor-"+string(role), role)
		call := func(method, path string, csrf bool) *httptest.ResponseRecorder {
			r := apiTestRequest(method, path, nil)
			r.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: token})
			if csrf {
				r.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(session.ID))
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		}
		if w = call("GET", path, false); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		if w = call("POST", path+"/check", false); w.Code != 403 {
			t.Fatal(w.Code)
		}
		w = call("POST", path+"/check", true)
		want := 400
		if role == model.AdminRoleViewer {
			want = 403
		}
		if w.Code != want {
			t.Fatalf("%s %d %s", role, w.Code, w.Body.String())
		}
	}
}
