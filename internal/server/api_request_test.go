package server

import (
	"io"
	"net/http"
	"net/http/httptest"
)

// API test clients explicitly opt into non-browser requests; origin attacks
// still carry their Origin header and cannot use this fallback.
func apiTestRequest(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.Header.Set("X-LazGate-Request", "1")
	return r
}
