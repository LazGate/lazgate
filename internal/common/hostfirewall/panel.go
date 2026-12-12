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
	return tcpListeners(ctx, run, port, ipv6, false)
}

// SSHActivationRequirements retains public SSH bindings when an inactive firewall is enabled.
func SSHActivationRequirements(ctx context.Context, run RunCommand, connection string, ipv6 bool) ([]firewall.Requirement, error) {
	ssh, err := firewall.ManagementSSHFlow(connection)
	if err != nil {
		return nil, err
	}
	entries, _, err := tcpListeners(ctx, run, ssh.Port, ipv6, true)
	if err != nil {
		return nil, err
	}
	for _, entry := range entries {
		if entry.Family == ssh.Family && (!entry.Destination.IsValid() || entry.Destination.Contains(ssh.Destination.Addr())) {
			return entries, nil
		}
	}
	return nil, fmt.Errorf("cannot verify management SSH listener on port %d", ssh.Port)
}

func tcpListeners(ctx context.Context, run RunCommand, port uint16, ipv6, sshOnly bool) ([]firewall.Requirement, bool, error) {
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
		reason := "TCP listener"
		if sshOnly {
			reason = "Management SSH"
		}
		flows = append(flows, firewall.Requirement{Flow: flow, Reason: reason})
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
			if sshOnly && !sshSocketOwner(line) {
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
