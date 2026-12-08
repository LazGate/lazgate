package provisioning

import (
	"errors"
	"net/netip"
	"strings"

	"laz/internal/common/country"
)

func NormalizeServerIP(value string) (string, error) {
	address, err := netip.ParseAddr(strings.TrimSpace(value))
	if err != nil || address.Zone() != "" {
		return "", errors.New("server IP must be an IPv4 or IPv6 literal without a port or zone")
	}
	return address.Unmap().String(), nil
}

func NormalizeServerRegion(value string) (string, error) {
	code := strings.ToUpper(strings.TrimSpace(value))
	if code == "" {
		return "", nil
	}
	if !country.Valid(code) {
		return "", errors.New("region must be a two-letter country code")
	}
	return code, nil
}

func SupportedCountries() []string { return country.Codes() }
