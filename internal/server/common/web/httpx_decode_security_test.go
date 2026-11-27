package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestJSONBodyBoundary(t *testing.T) {
	for name, decode := range map[string]func(http.ResponseWriter, *http.Request, any) bool{"decode": Decode, "strict": DecodeStrict} {
		t.Run(name, func(t *testing.T) {
			for _, tc := range []struct {
				name, body string
				status     int
			}{
				{"valid", `{"value":"ok"}`, 200},
				{"oversized", `{"value":"` + strings.Repeat("x", 1<<20) + `"}`, 413},
				{"trailing value", `{"value":"ok"} {"value":"other"}`, 400},
				{"trailing junk", `{"value":"ok"} junk`, 400},
				{"oversized trailing whitespace", `{"value":"ok"}` + strings.Repeat(" ", 1<<20), 413},
			} {
				t.Run(tc.name, func(t *testing.T) {
					r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(tc.body))
					r.ContentLength = -1 // Also enforce the limit for chunked/unknown-length requests.
					w := httptest.NewRecorder()
					var dst struct {
						Value string `json:"value"`
					}
					ok := decode(w, r, &dst)
					if ok != (tc.status == 200) || w.Code != tc.status {
						t.Fatalf("accepted=%v status=%d want=%d", ok, w.Code, tc.status)
					}
				})
			}
		})
	}
}
