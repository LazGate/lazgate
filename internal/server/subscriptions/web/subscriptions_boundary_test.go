package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
)

func TestSubscriptionPathsRejectMalformedTokensBeforeStorage(t *testing.T) {
	app := New(Config{})
	for _, raw := range []string{"invalid", util.New().String(), (accesstoken.Token{1}).String() + "=", strings.Repeat("A", 43)} {
		for _, route := range []struct {
			prefix  string
			handler http.HandlerFunc
			status  int
		}{
			{"/c/", app.shortSubscription, http.StatusNotFound},
			{"/hp/", app.hpSubscription, http.StatusUnauthorized},
			{"/sub/", app.subscription, http.StatusUnauthorized},
		} {
			w := httptest.NewRecorder()
			route.handler(w, httptest.NewRequest(http.MethodGet, route.prefix+raw, nil))
			if w.Code != route.status {
				t.Fatalf("%s: got %d want %d", route.prefix, w.Code, route.status)
			}
		}
	}
}
