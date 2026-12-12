package hostfirewall

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"laz/internal/common/firewall"
)

// CheckActivationSockets reconciles listeners actually exposed by the VPS with
// the plan. Unaccounted services require review instead of an automatic allow.
func CheckActivationSockets(ctx context.Context, run RunCommand, requirements []firewall.Requirement, publicIPv6 bool) error {
	var unknown []string
	for _, family := range []firewall.Family{firewall.IPv4, firewall.IPv6} {
		out, err := run(ObservationContext(ctx), fmt.Sprintf("LC_ALL=C ss -%d -H -lntupe", family))
		if err != nil {
			return err
		}
		for _, line := range strings.Split(out, "\n") {
			if strings.TrimSpace(line) == "" {
				continue
			}
			fields := strings.Fields(line)
			if len(fields) < 6 {
				return fmt.Errorf("invalid socket inventory for IPv%d", family)
			}
			host, portText, err := net.SplitHostPort(fields[4])
			if err != nil {
				return fmt.Errorf("invalid IPv%d listener address %q", family, fields[4])
			}
			port, err := strconv.ParseUint(portText, 10, 16)
			if err != nil || port == 0 {
				return fmt.Errorf("invalid listener port")
			}
			host, _, _ = strings.Cut(host, "%")
			addr, err := netip.ParseAddr(host)
			if host != "*" && err != nil {
				return fmt.Errorf("unknown listener address %q", host)
			}
			if addr.IsLoopback() {
				continue
			}
			var matched bool
			for _, req := range requirements {
				if req.Direction != firewall.Incoming || req.Transport != firewall.Transport(fields[0]) || req.Port != uint16(port) {
					continue
				}
				if req.Reason == "Management SSH" {
					// sshd can listen on both families even when the management flow is scoped.
					// With systemd socket activation, PID 1 can be the sole owner
					// until the next connection starts sshd. The kernel's socket
					// cgroup identifies the unit even when sshd is not running.
					if sshSocketOwner(line) {
						matched = true
						break
					}
					continue
				}
				dualStackIPv4 := !publicIPv6 && family == firewall.IPv6 && req.Family == firewall.IPv4 && (host == "*" || addr.IsUnspecified()) && strings.Contains(line, "v6only:0") && !req.Destination.IsValid()
				if dualStackIPv4 || req.Family == family && (!req.Destination.IsValid() || req.Destination.Contains(addr.Unmap())) {
					matched = true
					break
				}
			}
			if !matched {
				unknown = append(unknown, fmt.Sprintf("unaccounted IPv%d %s listener %s", family, fields[0], fields[4]))
			}
		}
	}
	if len(unknown) > 0 {
		slices.Sort(unknown)
		return errors.New(strings.Join(slices.Compact(unknown), "; "))
	}
	return nil
}

func sshSocketOwner(line string) bool {
	return strings.Contains(line, `("sshd",`) ||
		strings.Contains(line, `("systemd",pid=1,fd=`) &&
			slices.Contains(strings.Fields(line), "cgroup:/system.slice/ssh.socket")
}
