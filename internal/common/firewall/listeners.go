package firewall

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"
)

// Listener describes a protocol listener before the host's public
// address families are known.
type Listener struct {
	Transport Transport
	Address   string
	Reason    string
}

func ListenerRequirements(listeners []Listener, globalIPv6 bool) ([]Requirement, error) {
	var out []Requirement
	families := []Family{IPv4}
	if globalIPv6 {
		families = append(families, IPv6)
	}
	for _, l := range listeners {
		host, portText, err := net.SplitHostPort(l.Address)
		if err != nil {
			return nil, fmt.Errorf("адрес listener %q: %w", l.Address, err)
		}
		port, err := strconv.ParseUint(portText, 10, 16)
		if err != nil || port == 0 {
			return nil, fmt.Errorf("некорректный порт listener %q", l.Address)
		}
		listenerFamilies := families
		var destination netip.Prefix
		if host != "" {
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return nil, fmt.Errorf("не удалось определить привязку listener %q", l.Address)
			}
			addr = addr.Unmap()
			if addr.IsLoopback() {
				continue
			}
			if addr.Is4() {
				listenerFamilies = []Family{IPv4}
			} else {
				listenerFamilies = []Family{IPv6}
			}
			if !addr.IsUnspecified() {
				destination = netip.PrefixFrom(addr.WithZone(""), addr.BitLen())
			}
		}
		for _, family := range listenerFamilies {
			out = append(out, Requirement{
				Flow:   Flow{Family: family, Direction: Incoming, Transport: l.Transport, Port: uint16(port), Destination: destination},
				Reason: l.Reason,
			})
		}
	}
	return out, nil
}

// ManagedCaddyListeners covers HTTP-01 renewal and HTTPS.
func ManagedCaddyListeners(family Family) []Requirement {
	var entries []Requirement
	for _, port := range []uint16{80, 443} {
		entries = append(entries, Requirement{Flow: Flow{Family: family, Direction: Incoming, Transport: TCP, Port: port}, Reason: "managed Caddy listener"})
	}
	return entries
}
