package hostfirewall

import (
	"context"
	"errors"
	"strings"

	"gopkg.in/yaml.v3"

	"laz/internal/common/firewall"
)

// InstalledShoes reads the listener and probe settings from one snapshot.
// The returned password is only for the in-memory QUIC probe.
func InstalledShoes(ctx context.Context, run RunCommand, publicIPv6, outgoingIPv6 bool) ([]firewall.Requirement, string, error) {
	raw, err := ReadInstalledNetworkConfig(ctx, run, "shoes", "config.yaml", "root")
	if err != nil || raw == "" {
		return nil, "", err
	}
	return shoesFlows(raw, publicIPv6, outgoingIPv6)
}

func shoesFlows(raw string, publicIPv6, outgoingIPv6 bool) ([]firewall.Requirement, string, error) {
	var entries []struct {
		Address, Transport string
		Challenge          struct{ Listen []string }
		Protocol           struct {
			Type       string
			UDP        bool `yaml:"udp_enabled"`
			Obfs       *struct{ Type, Password string }
			Masquerade struct {
				Mode  string
				HTTP  string `yaml:"listen_http"`
				HTTPS string `yaml:"listen_https"`
			}
		}
	}
	invalid := errors.New("invalid installed Shoes network configuration")
	if yaml.Unmarshal([]byte(raw), &entries) != nil {
		return nil, "", invalid
	}
	var listeners []firewall.Listener
	var password string
	var found, udp bool
	add := func(transport firewall.Transport, address string) {
		if address == "" {
			return
		}
		// Shoes uses a dual-stack socket for the IPv6 wildcard on Linux.
		address = strings.TrimPrefix(address, "[::]")
		for _, l := range listeners {
			if l.Transport == transport && l.Address == address {
				return
			}
		}
		listeners = append(listeners, firewall.Listener{Transport: transport, Address: address, Reason: "Installed Shoes listener"})
	}
	for _, entry := range entries {
		for _, addr := range entry.Challenge.Listen {
			add(firewall.TCP, addr)
		}
		if entry.Transport == "" && entry.Address == "" {
			continue
		}
		p := entry.Protocol
		if found || entry.Transport != "quic" || p.Type != "hysteria2" || entry.Address == "" {
			return nil, "", invalid
		}
		found, udp = true, p.UDP
		add(firewall.UDP, entry.Address)
		if p.Obfs != nil {
			if p.Obfs.Type != "salamander" || p.Obfs.Password == "" {
				return nil, "", invalid
			}
			password = p.Obfs.Password
		}
		web := p.Masquerade
		if web.Mode == "auto" {
			add(firewall.TCP, "0.0.0.0:80")
			add(firewall.TCP, "0.0.0.0:443")
		} else {
			add(firewall.TCP, web.HTTP)
			add(firewall.TCP, web.HTTPS)
		}
	}
	if !found {
		return nil, "", invalid
	}
	flows, err := firewall.ListenerRequirements(listeners, publicIPv6)
	if err != nil {
		return nil, "", invalid
	}
	transports := []firewall.Transport{firewall.TCP}
	if udp {
		transports = append(transports, firewall.UDP)
	}
	return append(flows, firewall.ProxyEgressRequirements(transports, outgoingIPv6)...), password, nil
}
