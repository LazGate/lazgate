package server

import (
	"context"
	"encoding/json"
	"laz/internal/server/common/model"
	"laz/internal/server/common/notifications"
	"laz/internal/server/common/problems"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNotificationsAPIPersonalStateAndAuthorization(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{WebPrefix: "/admin"}, st)
	h := srv.Routes()
	path := "/admin/api/v1/notifications"
	if e := srv.problems.ReportProblem(context.Background(), problems.Observation{Key: "test", Kind: problems.Background, Subject: "cleanup"}); e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, apiTestRequest("GET", path, nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	for _, role := range []model.AdminRole{model.AdminRoleOwner, model.AdminRoleViewer} {
		session, token := createRouteTestAdminSession(t, srv, st, "notifications-"+string(role), role)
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
		w = call("GET", path, false)
		var page notifications.Page
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Unread != 1 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		read := path + "/" + page.Items[0].ID.String() + "/read"
		if w = call("POST", read, false); w.Code != 403 {
			t.Fatal("csrf", w.Code)
		}
		if w = call("POST", read, true); w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
		w = call("GET", path+"?unread=true", false)
		if json.Unmarshal(w.Body.Bytes(), &page) != nil || page.Unread != 0 || len(page.Items) != 0 {
			t.Fatal(w.Body.String())
		}
		for _, suffix := range []string{"?offset=-1", "?unread=wrong"} {
			if w = call("GET", path+suffix, false); w.Code != 400 {
				t.Fatal(w.Code)
			}
		}
		if w = call("POST", path+"/bad-id/read", true); w.Code != 400 {
			t.Fatal(w.Code)
		}
	}
}
