package hostfirewall

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"strings"

	"laz/internal/common/firewall"
)

// PanelListeners observes public gRPC sockets. Before the native panel starts,
// Go's wildcard TCP bind requests both available address families.
func PanelListeners(ctx context.Context, run RunCommand, ipv6, prospective bool) ([]firewall.Requirement, error) {
	flows, observed, err := PublicTCPListeners(ctx, run, 9443, ipv6)
	if err != nil {
		return nil, err
	}
	if !observed && prospective {
		for _, family := range []firewall.Family{firewall.IPv4, firewall.IPv6} {
			if family == firewall.IPv4 || ipv6 {
				flows = append(flows, firewall.Requirement{Flow: firewall.Flow{Family: family, Direction: firewall.Incoming, Transport: firewall.TCP, Port: 9443}, Reason: "panel listener"})
			}
		}
	}
	for i := range flows {
		flows[i].Reason = "panel listener"
	}
	return flows, nil
}

// PublicTCPListeners reports externally bound sockets and whether the port is occupied.
func PublicTCPListeners(ctx context.Context, run RunCommand, port uint16, ipv6 bool) ([]firewall.Requirement, bool, error) {
	var flows []firewall.Requirement
	observed := false
	add := func(f firewall.Family, addr netip.Addr) {
		if f == firewall.IPv6 && !ipv6 {
			return
		}
		flow := firewall.Flow{Family: f, Direction: firewall.Incoming, Transport: firewall.TCP, Port: port}
		if addr.IsValid() && !addr.IsUnspecified() {
			flow.Destination = netip.PrefixFrom(addr, addr.BitLen())
		}
		flows = append(flows, firewall.Requirement{Flow: flow, Reason: "TCP listener"})
	}
	for _, family := range []firewall.Family{firewall.IPv4, firewall.IPv6} {
		raw, err := run(ObservationContext(ctx), fmt.Sprintf("LC_ALL=C ss -%d -H -ltnpe 'sport = :%d'", family, port))
		if err != nil {
			return nil, false, err
		}
		for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
			if line == "" {
				continue
			}
			observed = true
			fields := strings.Fields(line)
			if len(fields) < 5 {
				return nil, false, fmt.Errorf("invalid panel socket inventory")
			}
			host, _, err := net.SplitHostPort(fields[3])
			if err != nil {
				return nil, false, err
			}
			var addr netip.Addr
			if host != "*" {
				addr, err = netip.ParseAddr(host)
				if err != nil {
					return nil, false, err
				}
				if addr.IsLoopback() || addr.IsLinkLocalUnicast() {
					continue
				}
			}
			add(family, addr)
			if family == firewall.IPv6 && (!addr.IsValid() || addr.IsUnspecified()) && strings.Contains(line, "v6only:0") {
				add(firewall.IPv4, netip.Addr{})
			}
		}
	}
	normalized, err := firewall.Requirements(flows)
	return normalized, observed, err
}
