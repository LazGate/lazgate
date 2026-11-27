package networkprobe

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strings"
)

type OutgoingIPv6Mode string

const (
	IPv6Auto OutgoingIPv6Mode = "auto"
	IPv6Off  OutgoingIPv6Mode = "off"
	IPv6On   OutgoingIPv6Mode = "on"
)

func (m OutgoingIPv6Mode) Validate() error {
	switch m {
	case "", IPv6Auto, IPv6Off, IPv6On:
		return nil
	default:
		return fmt.Errorf("invalid outgoing_ipv6 mode")
	}
}

// DetectOutgoingIPv6 runs on the VPN host. SSH/execution errors must not silently
// become a negative detection result; ordinary network failures may do so.
func DetectOutgoingIPv6(ctx context.Context, mode OutgoingIPv6Mode, run func(context.Context, string) (string, error)) (bool, error) {
	if err := mode.Validate(); err != nil {
		return false, err
	}
	if mode == IPv6Off {
		return false, nil
	}
	if mode == IPv6On {
		return true, nil
	}
	raw, err := run(ctx, "ip -j -6 address show scope global")
	if err != nil {
		return false, fmt.Errorf("inspect outgoing IPv6 addresses: %w", err)
	}
	var devices []struct {
		Operstate string `json:"operstate"`
		Addresses []struct {
			Local      string `json:"local"`
			Tentative  bool   `json:"tentative"`
			Deprecated bool   `json:"deprecated"`
			DADFailed  bool   `json:"dadfailed"`
		} `json:"addr_info"`
	}
	if err := json.Unmarshal([]byte(raw), &devices); err != nil {
		return false, fmt.Errorf("inspect outgoing IPv6 addresses: %w", err)
	}
	found := false
	for _, d := range devices {
		if d.Operstate == "DOWN" {
			continue
		}
		for _, a := range d.Addresses {
			ip, e := netip.ParseAddr(a.Local)
			if e == nil && ip.Is6() && !ip.Is4In6() && ip.IsGlobalUnicast() && !ip.IsPrivate() && !a.Tentative && !a.Deprecated && !a.DADFailed {
				found = true
			}
		}
	}
	if !found {
		return false, nil
	}
	// Fixed independent destinations, certificate validation, no proxy or IPv4
	// fallback. Any HTTP response proves connectivity, including rate limiting.
	out, err := run(ctx, `set -eu
command -v curl >/dev/null
for target in 'one.one.one.one|2606:4700:4700::1111' 'dns.google|2001:4860:4860::8888'; do
 host=${target%%|*}; address=${target#*|}
 if ip -6 route get "$address" >/dev/null 2>&1 && curl --ipv6 --noproxy '*' --silent --show-error --connect-timeout 4 --max-time 8 --resolve "$host:443:[$address]" --output /dev/null "https://$host/" 2>/dev/null; then
  printf 'IPV6_OK\n'; exit 0
 fi
done
printf 'IPV6_UNAVAILABLE\n'
`)
	if err != nil {
		return false, fmt.Errorf("check outgoing IPv6 connectivity: %w", err)
	}
	switch strings.TrimSpace(out) {
	case "IPV6_OK":
		return true, nil
	case "IPV6_UNAVAILABLE":
		return false, nil
	default:
		return false, fmt.Errorf("invalid outgoing IPv6 probe response")
	}
}
