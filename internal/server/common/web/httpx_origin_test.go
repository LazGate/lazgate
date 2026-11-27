package web

import (
	"net/http/httptest"
	"testing"
)

func TestSameOrigin(t *testing.T) {
	for _, tc := range []struct {
		name, origin, referer, header, site, base string
		want                                      bool
	}{
		{name: "missing"}, {name: "explicit CLI", header: "1", want: true},
		{name: "cross site CLI header", header: "1", site: "cross-site"},
		{name: "same", origin: "http://example.test:8080", want: true},
		{name: "wrong port", origin: "http://example.test:8081"},
		{name: "wrong scheme", origin: "https://example.test:8080"},
		{name: "null", origin: "null"}, {name: "userinfo", origin: "http://user@example.test:8080"},
		{name: "referer", referer: "http://example.test:8080/admin", want: true},
		{name: "proxy", origin: "https://public.test", base: "https://public.test", want: true},
		{name: "conflicting referer", origin: "http://example.test:8080", referer: "http://evil.test/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("POST", "http://example.test:8080/admin", nil)
			r.Header.Set("Origin", tc.origin)
			r.Header.Set("Referer", tc.referer)
			r.Header.Set("X-LazGate-Request", tc.header)
			r.Header.Set("Sec-Fetch-Site", tc.site)
			if got := SameOrigin(r, tc.base); got != tc.want {
				t.Fatalf("got %v", got)
			}
		})
	}
}
