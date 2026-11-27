package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUserWebRoutes(t *testing.T) {
	a := &App{webPrefix: "/admin", appName: "LazGate"}
	for _, path := range []string{"/users", "/users/deleted", "/user/user-1", "/user/user-1/deleted-connections"} {
		t.Run(path, func(t *testing.T) {
			w := httptest.NewRecorder()
			a.webIndex(w, httptest.NewRequest(http.MethodGet, "/admin"+path, nil))
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "id=\"app\"") {
				t.Fatalf("expected Vue page, got status %d: %s", w.Code, w.Body.String())
			}
		})
	}
}
