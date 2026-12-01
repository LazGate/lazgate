// Package domainname canonicalizes DNS names at configuration boundaries.
package domainname

import (
	"errors"
	"golang.org/x/net/idna"
	"net/netip"
	"regexp"
	"strings"
)

// Domain returns a lower-case ASCII DNS name without a root dot. Single labels
// are valid (for example a routing suffix or localhost); IPs and wildcards are not.
func Domain(value string) (string, error) { return asciiName(value, true) }

// Label canonicalizes one DNS label, including numeric subdomain labels.
func Label(value string) (string, error) {
	name, err := asciiName(value, false)
	if err != nil || strings.Contains(name, ".") {
		return "", errors.New("invalid DNS label")
	}
	return name, nil
}

var ipAliasPart = regexp.MustCompile(`^(?:[0-9]+|0x[0-9a-f]+)$`)

func asciiName(value string, rejectNumeric bool) (string, error) {
	name, err := idna.Lookup.ToASCII(strings.TrimSpace(value))
	if err != nil {
		return "", errors.New("invalid IDN domain")
	}
	name = strings.ToLower(strings.TrimSuffix(name, "."))
	if len(name) == 0 || len(name) > 253 {
		return "", errors.New("invalid domain length")
	}
	ipAlias := true
	for _, label := range strings.Split(name, ".") {
		ipAlias = ipAlias && ipAliasPart.MatchString(label)
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", errors.New("invalid domain label")
		}
		for _, c := range label {
			if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
				return "", errors.New("invalid domain character")
			}
		}
	}
	if ipAlias && rejectNumeric {
		return "", errors.New("IP address is not a domain")
	}
	return name, nil
}

// Suffix accepts the UI shorthand *.example.com; suffix semantics already
// include the bare domain and its subdomains, so no wildcard is stored.
func Suffix(value string) (string, error) {
	return Domain(strings.TrimPrefix(strings.TrimSpace(value), "*."))
}

// Host accepts either a DNS name or an unscoped IP literal, optionally bracketed
// for IPv6. Its result has no brackets or port and is safe for net.JoinHostPort.
func Host(value string) (string, error) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		ip, err := netip.ParseAddr(value[1 : len(value)-1])
		if err != nil || !ip.Is6() || ip.Zone() != "" {
			return "", errors.New("invalid IPv6 host")
		}
		return ip.String(), nil
	}
	if ip, err := netip.ParseAddr(value); err == nil {
		if ip.Zone() != "" {
			return "", errors.New("scoped IP host is unsupported")
		}
		return ip.String(), nil
	}
	return Domain(value)
}
