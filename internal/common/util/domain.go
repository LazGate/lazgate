package util

import (
	"net/netip"
	"strings"
)

// PublicDomain accepts an ASCII DNS name suitable for a public TLS identity.
// IDNs must be converted to their ASCII representation at the input boundary.
func PublicDomain(value string) bool {
	if len(value) > 253 || !strings.Contains(value, ".") {
		return false
	}
	if _, err := netip.ParseAddr(value); err == nil {
		return false
	}
	numeric := true
	for _, label := range strings.Split(value, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range label {
			if c < '0' || c > '9' {
				numeric = false
			}
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-') {
				return false
			}
		}
	}
	return !numeric
}
