package web

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/httprate"
)

func TestTrustedProxy(t *testing.T) {
	middleware, err := TrustedProxy([]string{"127.0.0.1/32", "::1/128", "10.0.0.2/32"})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, peer, chain, proto, wantIP string
		tls, https                       bool
	}{
		{"untrusted", "192.0.2.1:123", "198.51.100.1", "https", "192.0.2.1", false, false},
		{"trusted", "127.0.0.1:123", "198.51.100.1", "https", "198.51.100.1", false, true},
		{"ipv6 peer", "[::1]:123", "2001:db8::1", "https", "2001:db8::", false, true},
		{"mapped peer", "[::ffff:127.0.0.1]:123", "198.51.100.1", "http", "198.51.100.1", false, false},
		{"chain", "127.0.0.1:123", "198.51.100.1, 10.0.0.2", "https", "198.51.100.1", false, true},
		{"forged left", "127.0.0.1:123", "203.0.113.99, 198.51.100.1", "http", "198.51.100.1", false, false},
		{"malformed", "127.0.0.1:123", "198.51.100.1, bad", "https,http", "127.0.0.1", false, false},
		{"missing", "127.0.0.1:123", "", "", "127.0.0.1", false, false},
		{"native TLS", "192.0.2.1:123", "198.51.100.1", "http", "192.0.2.1", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := httptest.NewRequest("GET", "http://example.test/", nil)
			r.RemoteAddr = tc.peer
			r.Header.Set("X-Forwarded-For", tc.chain)
			r.Header.Set("X-Forwarded-Proto", tc.proto)
			r.Header.Set("Forwarded", "for=203.0.113.99;proto=https")
			r.Header.Set("X-Real-IP", "203.0.113.99")
			r.Header.Set("True-Client-IP", "203.0.113.99")
			if tc.tls {
				r.TLS = &tls.ConnectionState{}
			}
			middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				ip, _ := httprate.KeyByIP(r)
				if ip != tc.wantIP {
					t.Errorf("IP = %q, want %q", ip, tc.wantIP)
				}
				if RequestIsHTTPS(r) != tc.https {
					t.Error("incorrect HTTPS")
				}
				wantScheme := "http://"
				if tc.https {
					wantScheme = "https://"
				}
				if !strings.HasPrefix(AbsoluteURL("")(r, "/register"), wantScheme) {
					t.Error("incorrect URL scheme")
				}
				for _, header := range []string{"X-Forwarded-For", "X-Forwarded-Proto", "Forwarded", "X-Real-IP", "True-Client-IP"} {
					if r.Header.Get(header) != "" {
						t.Errorf("raw header retained: %s", header)
					}
				}
			})).ServeHTTP(httptest.NewRecorder(), r)
		})
	}
	if _, err := TrustedProxy([]string{"not-a-cidr"}); err == nil {
		t.Fatal("invalid CIDR accepted")
	}
}

func TestProxyRateLimit(t *testing.T) {
	for _, trusted := range []bool{false, true} {
		t.Run(map[bool]string{false: "direct", true: "proxy"}[trusted], func(t *testing.T) {
			var cidrs []string
			if trusted {
				cidrs = []string{"127.0.0.1/32"}
			}
			middleware, err := TrustedProxy(cidrs)
			if err != nil {
				t.Fatal(err)
			}
			h := middleware(httprate.LimitByIP(2, time.Minute)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })))
			request := func(peer, forwarded string) int {
				r := httptest.NewRequest("POST", "http://example.test/login", nil)
				r.RemoteAddr = peer
				r.Header.Set("X-Forwarded-For", forwarded)
				r.Header.Set("True-Client-IP", forwarded)
				r.Header.Set("X-Real-IP", forwarded)
				w := httptest.NewRecorder()
				h.ServeHTTP(w, r)
				return w.Code
			}
			peer := "127.0.0.1:123"
			for i := 0; i < 2; i++ {
				if status := request(peer, "198.51.100.1"); status != 204 {
					t.Fatalf("initial: %d", status)
				}
			}
			if status := request(peer, "203.0.113.99, 198.51.100.1"); status != 429 {
				t.Fatalf("spoof bypassed limit: %d", status)
			}
			if !trusted {
				peer = "192.0.2.2:123"
			}
			if status := request(peer, "198.51.100.2"); status != 204 {
				t.Fatalf("independent client blocked: %d", status)
			}
		})
	}
}
