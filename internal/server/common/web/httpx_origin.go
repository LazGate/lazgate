package web

import (
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Explicit API clients without browser origin headers must opt in with a custom
// header. Browsers cannot send it cross-origin without a successful CORS preflight.
func SameOrigin(r *http.Request, publicURL string) bool {
	origin, referer := r.Header.Get("Origin"), r.Header.Get("Referer")
	if origin == "" && referer == "" {
		return r.Header.Get("X-LazGate-Request") == "1" && (r.Header.Get("Sec-Fetch-Site") == "" || r.Header.Get("Sec-Fetch-Site") == "same-origin")
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	expected := &url.URL{Scheme: scheme, Host: r.Host}
	if configured, err := url.Parse(publicURL); err == nil && configured.Host != "" {
		expected = configured
	}
	for _, raw := range []string{origin, referer} {
		if raw == "" {
			continue
		}
		u, err := url.Parse(raw)
		if err != nil || u.User != nil || u.Opaque != "" || u.Host == "" || !strings.EqualFold(u.Scheme, expected.Scheme) || canonicalHost(u) != canonicalHost(expected) {
			return false
		}
	}
	return true
}
func canonicalHost(u *url.URL) string {
	port := u.Port()
	if port == "" {
		if strings.EqualFold(u.Scheme, "https") {
			port = "443"
		} else {
			port = "80"
		}
	}
	return net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}
