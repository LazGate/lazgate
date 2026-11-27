package web

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
)

type proxyHTTPSKey struct{}

// RequestIsHTTPS never trusts raw request headers. Only TrustedProxy may
// supply the forwarded scheme after authenticating the immediate peer by IP.
func RequestIsHTTPS(r *http.Request) bool {
	forwarded, _ := r.Context().Value(proxyHTTPSKey{}).(bool)
	return r.TLS != nil || forwarded
}

func TrustedProxy(cidrs []string) (func(http.Handler) http.Handler, error) {
	prefixes := make([]netip.Prefix, 0, len(cidrs))
	for _, value := range cidrs {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(value))
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy CIDR %q: %w", value, err)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	trusted := func(ip netip.Addr) bool {
		for _, prefix := range prefixes {
			if prefix.Contains(ip.Unmap()) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			peer := r.RemoteAddr
			if host, _, err := net.SplitHostPort(peer); err == nil {
				peer = host
			}
			ip, err := netip.ParseAddr(peer)
			https := false
			client := r.RemoteAddr
			if err == nil && trusted(ip) {
				proto := r.Header.Values("X-Forwarded-Proto")
				https = len(proto) == 1 && strings.EqualFold(strings.TrimSpace(proto[0]), "https")
				chain := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
				candidate := ip.Unmap()
				valid := true
				// Stop at the first untrusted hop; everything to its left can be forged.
				for i := len(chain) - 1; i >= 0 && trusted(candidate); i-- {
					address, parseErr := netip.ParseAddr(strings.TrimSpace(chain[i]))
					if parseErr != nil || address.Zone() != "" {
						valid = false
						break
					}
					candidate = address.Unmap()
				}
				if valid {
					client = net.JoinHostPort(candidate.String(), "0")
				}
			}
			r = r.Clone(context.WithValue(r.Context(), proxyHTTPSKey{}, https))
			r.RemoteAddr = client
			for key := range r.Header {
				if strings.HasPrefix(strings.ToLower(key), "x-forwarded-") {
					r.Header.Del(key)
				}
			}
			for _, key := range []string{"Forwarded", "X-Real-IP", "True-Client-IP"} {
				r.Header.Del(key)
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}
