package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
)

// API test clients explicitly opt into non-browser requests; origin attacks
// still carry their Origin header and cannot use this fallback.
func apiTestRequest(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.Host = "admin.localhost"
	if strings.HasPrefix(r.URL.Path, "/api/v1/") || strings.HasPrefix(r.URL.Path, "/assets/") || len(r.URL.Path) == 44 && !strings.Contains(r.URL.Path[1:], "/") {
		r.Host = "client.localhost"
	}
	if r.URL.Path == "/" || r.URL.Path == "/healthz" || r.URL.Path == "/robots.txt" {
		r.Host = "localhost"
	}
	r.Header.Set("X-LazGate-Request", "1")
	return r
}
