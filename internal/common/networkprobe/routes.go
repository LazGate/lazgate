package networkprobe

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
)

func CheckRouteOverlap(raw []byte, ignoredInterface string, subnets ...netip.Prefix) error {
	var routes []struct {
		Dst string `json:"dst"`
		Dev string `json:"dev"`
	}
	if err := json.Unmarshal(raw, &routes); err != nil {
		return errors.New("invalid host route response")
	}
	for _, r := range routes {
		if r.Dst == "" || r.Dst == "default" || (ignoredInterface != "" && r.Dev == ignoredInterface) {
			continue
		}
		p, err := netip.ParsePrefix(r.Dst)
		if err != nil {
			addr, e := netip.ParseAddr(r.Dst)
			if e != nil {
				continue
			}
			p = netip.PrefixFrom(addr, addr.BitLen())
		}
		for _, subnet := range subnets {
			if p.Overlaps(subnet) {
				return fmt.Errorf("VPN subnet %s overlaps existing route %s", subnet, p)
			}
		}
	}
	return nil
}
