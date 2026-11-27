package native

import (
	"encoding/json"
	"errors"
	"net/netip"
)

func checkAWGRoutes(raw string, subnet netip.Prefix) error {
	var routes []struct {
		Dst string `json:"dst"`
	}
	if err := json.Unmarshal([]byte(raw), &routes); err != nil {
		return errors.New("invalid host route response")
	}
	for _, route := range routes {
		if route.Dst == "" || route.Dst == "default" {
			continue
		}
		prefix, err := netip.ParsePrefix(route.Dst)
		if err != nil {
			continue
		}
		if prefix.Overlaps(subnet) {
			return errors.New("AWG_INTERFACE_FAILED: VPN subnet overlaps an existing route")
		}
	}
	return nil
}
