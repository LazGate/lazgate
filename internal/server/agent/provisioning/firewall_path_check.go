package provisioning

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/common/firewall"
	"laz/internal/common/hostfirewall"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/quic-go/quic-go"
)

// Only a standalone observation gap is advisory. Never suppress joined
// errors, cancelled checks or a failure to persist the journal entry.
func trafficCheck(ctx context.Context, name, host string, check func(*sshActionDetails) error) error {
	details := &sshActionDetails{Kind: "check", Host: host}
	finish, err := beginSSHAction(withActionName(ctx, name), "Panel", details)
	if err != nil {
		return err
	}
	err = check(details)
	if _, idle := err.(*hostfirewall.UnobservedTraffic); idle && ctx.Err() == nil {
		details.TrafficUnobserved = true
		return finish(err)
	}
	if ctx.Err() != nil {
		err = errors.Join(err, ctx.Err())
	}
	return errors.Join(err, finish(err))
}

func VerifyInstalledTraffic(ctx context.Context, run RunCommand, requirements []firewall.Requirement) error {
	return trafficCheck(ctx, "Verify bidirectional VPN forwarding", "", func(details *sshActionDetails) error {
		return hostfirewall.VerifyInstalledTraffic(ObservationContext(ctx), run, requirements)
	})
}

// VerifyTargetPaths re-reads the installed service configuration after it is applied.
// Only new or changed network permissions require a new observation.
func VerifyTargetPaths(ctx context.Context, run RunCommand, components []string, host string, before []firewall.PlanEntry) error {
	return trafficCheck(ctx, "Verify changed VPN ports and transit", host, func(details *sshActionDetails) error {
		return verifyTargetPaths(ctx, run, components, host, before, details)
	})
}

func verifyTargetPaths(ctx context.Context, run RunCommand, components []string, host string, before []firewall.PlanEntry, details *sshActionDetails) error {
	read := ObservationContext(ctx)
	ipv6, e := run(read, firewall.InspectPublicIPv6)
	if e != nil {
		return e
	}
	v6 := strings.TrimSpace(ipv6) == "GLOBAL6: yes"
	var paths []firewall.Requirement
	var hysteriaConfig, shoesPassword string
	for _, component := range components {
		var current []firewall.Requirement
		switch component {
		case "shoes":
			current, shoesPassword, e = hostfirewall.InstalledShoes(read, run, v6, v6)
		case "amnezia":
			current, e = hostfirewall.InstalledAWGFirewall(read, run, v6)
		case "masque":
			current, e = hostfirewall.InstalledMasqueFirewall(read, run)
		case "hysteria":
			hysteriaConfig, e = hostfirewall.ReadInstalledNetworkConfig(read, run, "hysteria", "config.yaml", "hysteria")
			if e == nil && hysteriaConfig != "" {
				current, e = hostfirewall.InstalledHysteriaFlowsFromConfig(read, run, hysteriaConfig, v6, v6)
			}
		default:
			return fmt.Errorf("unknown VPN component %q", component)
		}
		if e != nil {
			return e
		}
		if len(current) == 0 {
			return fmt.Errorf("installed %s network configuration unavailable", component)
		}
		for _, path := range current {
			if slices.ContainsFunc(before, func(p firewall.PlanEntry) bool { return p.Flow == path.Flow && p.Component == component }) {
				continue
			}
			if path.Direction == firewall.Incoming || path.Direction == firewall.Routed || path.Reason == "Installed Hysteria 2 cascade exit" {
				path.Component = component
				paths = append(paths, path)
			}
		}
	}
	if len(paths) == 0 {
		details.Output = "No changed VPN ports or routes"
		return nil
	}
	var packets []firewall.Requirement
	var failures []error
	probeCtx, cancel := context.WithCancel(ctx)
	var probes sync.WaitGroup
	replies := map[firewall.Flow]chan struct{}{}
	defer func() { cancel(); probes.Wait() }()
	for _, path := range paths {
		if path.Direction == firewall.Routed {
			packets = append(packets, path)
		}
		if path.Direction != firewall.Incoming {
			continue
		}
		addr := host
		if path.Destination.IsValid() && path.Destination.Bits() == path.Destination.Addr().BitLen() {
			addr = path.Destination.Addr().String()
		}
		if ip, err := netip.ParseAddr(addr); err == nil && ip.Unmap().Is4() != (path.Family == firewall.IPv4) {
			// SSH may use the other address family. Ask the host for its selected
			// source address without sending a packet or changing its routes.
			target := "1.1.1.1"
			if path.Family == firewall.IPv6 {
				target = "2606:4700:4700::1111"
			}
			data, e := run(read, fmt.Sprintf("ip -%d -j route get %s", path.Family, target))
			var routes []struct {
				Source netip.Addr `json:"prefsrc"`
			}
			if e != nil || json.Unmarshal([]byte(data), &routes) != nil || len(routes) != 1 || !routes[0].Source.IsGlobalUnicast() || routes[0].Source.Unmap().Is4() != (path.Family == firewall.IPv4) {
				failures = append(failures, fmt.Errorf("cannot determine external address for %s", path.Flow))
				continue
			}
			addr = routes[0].Source.String()
		}
		endpoint := net.JoinHostPort(addr, strconv.Itoa(int(path.Port)))
		if path.Transport == firewall.TCP {
			dial := net.Dialer{Timeout: 4 * time.Second}
			conn, e := dial.DialContext(ctx, fmt.Sprintf("tcp%d", path.Family), endpoint)
			if e != nil {
				failures = append(failures, fmt.Errorf("external %s: %w", path.Flow, e))
				continue
			}
			conn.Close()
		} else {
			packets = append(packets, path)
			if path.Component != "amnezia" {
				var obfs hysteriaProbeObfs
				if path.Component == "shoes" && shoesPassword != "" {
					obfs.Type = "salamander"
					obfs.Salamander.Password = shoesPassword
				}
				if path.Component == "hysteria" {
					obfs, e = parseHysteriaProbeObfs(hysteriaConfig)
					if e != nil {
						return e
					}
				}
				socket, err := net.ListenUDP(fmt.Sprintf("udp%d", path.Family), nil)
				if err != nil {
					return err
				}
				wire, err := obfs.wrap(socket)
				if err != nil {
					socket.Close()
					return fmt.Errorf("invalid QUIC probe transport: %w", err)
				}
				received := make(chan struct{})
				replies[path.Flow] = received
				probes.Go(func() { stimulateQUIC(probeCtx, addr, path.Port, path.Family, wire, received) })
			}
		}
	}
	if e = hostfirewall.VerifyCascadeExit(read, run, paths); e != nil {
		failures = append(failures, e)
	}
	trafficErr := hostfirewall.ObserveVPNPackets(read, run, packets)
	if len(failures) > 0 {
		return errors.Join(append(failures, trafficErr)...)
	}
	if trafficErr != nil {
		return trafficErr
	}
	// Capture on the VPS can see the reply just before it arrives at the panel.
	// Wait for that independent receipt before deciding the release outcome.
	wait, cancelWait := context.WithTimeout(ctx, 3*time.Second)
	defer cancelWait()
	for flow, received := range replies {
		select {
		case <-received:
			continue
		default:
		}
		select {
		case <-received:
		case <-wait.Done():
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return &hostfirewall.UnobservedTraffic{Paths: "external QUIC response for " + flow.String()}
		}
	}
	var names []string
	for _, path := range paths {
		names = append(names, path.Flow.String())
	}
	details.Output = "Verified: " + strings.Join(names, ", ")
	return nil
}

// A handshake using the installed listener transport makes an idle service reply.
// The remote observer checks the actual address family and response on the wire.
func stimulateQUIC(ctx context.Context, host string, port uint16, family firewall.Family, socket net.PacketConn, received chan struct{}) {
	defer socket.Close()
	addresses, err := net.DefaultResolver.LookupNetIP(ctx, fmt.Sprintf("ip%d", family), host)
	if err != nil || len(addresses) == 0 {
		return
	}
	endpoint := net.UDPAddrFromAddrPort(netip.AddrPortFrom(addresses[0].Unmap(), port))
	transport := quic.Transport{Conn: socket}
	defer transport.Close()
	for ctx.Err() == nil {
		attempt, stop := context.WithTimeout(ctx, 2*time.Second)
		conn, err := transport.Dial(attempt, endpoint, &tls.Config{NextProtos: []string{"h3"}, ServerName: host}, nil)
		if err == nil {
			select {
			case <-received:
			default:
				close(received)
			}
			conn.CloseWithError(0, "")
		} else {
			// A correlated remote QUIC close proves UDP return traffic even if
			// this reachability client and the VPN negotiate different ALPNs.
			var remote *quic.TransportError
			var certificate *tls.CertificateVerificationError
			if (errors.As(err, &remote) && remote.Remote) || errors.As(err, &certificate) {
				select {
				case <-received:
				default:
					close(received)
				}
			}
		}
		stop()
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}

func VerifyInstallationPaths(ctx context.Context, run RunCommand, component, host string) error {
	_, before, _, err := HostActivationFacts(ctx)
	if err != nil {
		return err
	}
	return VerifyTargetPaths(ctx, run, []string{component}, host, before)
}
