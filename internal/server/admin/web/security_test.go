package web

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"laz/internal/server/common/web/ratelimit"
)

func TestMutationGuardRequiresOriginOrExplicitAPIClient(t *testing.T) {
	a := &App{publicBaseURL: "https://example.test"}
	for _, tc := range []struct {
		origin, api string
		want        int
	}{{"", "", 403}, {"", "1", 204}, {"https://admin.example.test", "", 204}, {"https://example.test", "", 403}, {"https://client.example.test", "", 403}, {"https://example.test:444", "1", 403}, {"http://example.test", "1", 403}} {
		r := httptest.NewRequest("POST", "http://internal/admin", nil)
		r.Header.Set("Origin", tc.origin)
		r.Header.Set("X-LazGate-Request", tc.api)
		w := httptest.NewRecorder()
		a.sameOriginGuard(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })).ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Fatalf("origin=%s api=%s status=%d", tc.origin, tc.api, w.Code)
		}
	}
}
func TestAdminMutationRateLimitDoesNotThrottleReadOnlyStatus(t *testing.T) {
	a := &App{rateLimits: ratelimit.Config{Enabled: true, MutationsPerMinute: 1}.Normalize()}
	h := a.limitMutations(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, tc := range []struct {
		method string
		status int
	}{{"POST", 204}, {"POST", 429}, {"GET", 204}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, "/", nil))
		if w.Code != tc.status {
			t.Fatalf("%s: %d", tc.method, w.Code)
		}
	}
}
