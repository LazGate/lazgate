package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	accesstoken "laz/internal/common/security/token"
	adminauthsvc "laz/internal/server/admin"
)

func TestAdminRoutesRejectMalformedIDsBeforeStorage(t *testing.T) {
	app := &App{webPrefix: "/admin"}
	for _, id := range []string{"fake-id", "00000000-0000-0000-0000-000000000000", "662c7d1dd2af407bb582a97c71523ac9"} {
		for _, path := range []string{"/admin/api/v1/admins/" + id + "/revoke-sessions", "/admin/api/v1/admin-invites/" + id + "/revoke"} {
			r := httptest.NewRequest(http.MethodPost, path, nil)
			r = r.WithContext(adminauthsvc.WithPrincipal(r.Context(), adminauthsvc.Principal{Role: adminauthsvc.RoleOwner}))
			w := httptest.NewRecorder()
			if strings.Contains(path, "admin-invites") {
				app.adminInviteSubroutes(w, r)
			} else {
				app.adminSubroutes(w, r)
			}
			if w.Code != http.StatusBadRequest {
				t.Fatalf("%s: got %d", path, w.Code)
			}
		}
	}
}

func TestEnrollRejectsMalformedTokenBeforeStorage(t *testing.T) {
	app := &App{}
	valid := (accesstoken.Token{1}).String()
	for _, raw := range []string{"", "fake-token", valid + "=", " " + valid, strings.Repeat("A", 43)} {
		r := httptest.NewRequest(http.MethodPost, "/auth/enroll", strings.NewReader(`{"invite_token":"`+raw+`"}`))
		r.Header.Set("X-LazGate-Request", "1")
		w := httptest.NewRecorder()
		app.enrollAdmin(w, r)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("got %d for malformed token", w.Code)
		}
	}
}
