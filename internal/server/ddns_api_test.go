package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestDDNSAPIAuthorization(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{WebPrefix: "/admin"}, st)
	h := srv.Routes()
	path := "/admin/api/v1/ddns"
	w := httptest.NewRecorder()
	h.ServeHTTP(w, apiTestRequest("GET", path, nil))
	if w.Code != 401 {
		t.Fatal(w.Code)
	}
	for _, role := range []model.AdminRole{model.AdminRoleOwner, model.AdminRoleViewer} {
		session, token := createRouteTestAdminSession(t, srv, st, "ddns-"+string(role), role)
		call := func(method, suffix, body string, csrf bool) *httptest.ResponseRecorder {
			r := apiTestRequest(method, path+suffix, bytes.NewBufferString(body))
			r.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: token})
			if csrf {
				r.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(session.ID))
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			return w
		}
		w = call("GET", "", "", false)
		if w.Code != 200 || strings.Contains(w.Body.String(), "token") {
			t.Fatal(w.Code, w.Body.String())
		}
		for _, route := range []struct{ method, path string }{{"POST", ""}, {"POST", "/domains"}, {"PUT", "/default"}, {"PUT", "/" + util.New().String()}, {"DELETE", "/" + util.New().String()}, {"POST", "/" + util.New().String() + "/check"}} {
			if w = call(route.method, route.path, `{}`, false); w.Code != 403 {
				t.Fatal("csrf", w.Code)
			}
			if role == model.AdminRoleViewer {
				if w = call(route.method, route.path, `{}`, true); w.Code != 403 {
					t.Fatal("viewer mutation", w.Code)
				}
			}
		}
		if role == model.AdminRoleOwner {
			w = call("POST", "", `{"provider":"unknown","name":"test","token":"secret"}`, true)
			if w.Code != 400 || strings.Contains(w.Body.String(), "secret") {
				t.Fatal(w.Code, w.Body.String())
			}
			if w = call("PUT", "/default", `{"id":null}`, true); w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			for _, body := range []string{`{"id":"bad"}`, `{"id":"` + util.New().String() + `"}`} {
				w = call("PUT", "/default", body, true)
				if w.Code != 400 && w.Code != 404 {
					t.Fatal(w.Code, w.Body.String())
				}
			}
		}
	}
}

func TestDDNSAPINeverReturnsToken(t *testing.T) {
	st := newRouteTestStore(t)
	if _, err := store.WrapSecrets(st, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"); err != nil {
		t.Fatal(err)
	}
	srv := newTestServer(t, Config{WebPrefix: "/admin"}, st)
	e := ddns.Entry{ID: util.New(), Name: "test", Provider: ddns.Dynv6, Domain: "v6.rocks", Subdomain: "my", ZoneID: "1", Token: "never-expose-me"}
	if err := st.SaveDDNS(context.Background(), e, true); err != nil {
		t.Fatal(err)
	}
	_, token := createRouteTestAdminSession(t, srv, st, "ddns-list", model.AdminRoleOwner)
	r := apiTestRequest("GET", "/admin/api/v1/ddns", nil)
	r.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: token})
	w := httptest.NewRecorder()
	srv.Routes().ServeHTTP(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), "never-expose") || strings.Contains(w.Body.String(), "token") {
		t.Fatal(w.Code, w.Body.String())
	}
	var data struct {
		Items []ddns.Entry `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &data); err != nil || len(data.Items) != 1 {
		t.Fatal(err, w.Body.String())
	}
}
