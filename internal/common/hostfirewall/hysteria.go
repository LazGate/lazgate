package hostfirewall

import (
	"context"
	"fmt"

	"gopkg.in/yaml.v3"

	"laz/internal/common/firewall"
	hyconfig "laz/internal/common/protocol/hysteria/config"
)

// Read only network fields. Hysteria's native file can also contain secrets,
// which must never enter a plan or a parser diagnostic.
func InstalledHysteriaFlows(ctx context.Context, run RunCommand, publicIPv6, outgoingIPv6 bool) ([]firewall.Requirement, error) {
	raw, err := ReadInstalledNetworkConfig(ctx, run, "hysteria", "config.yaml", "hysteria")
	if err != nil || raw == "" {
		return nil, err
	}
	return InstalledHysteriaFlowsFromConfig(ctx, run, raw, publicIPv6, outgoingIPv6)
}

func InstalledHysteriaFlowsFromConfig(ctx context.Context, run RunCommand, raw string, publicIPv6, outgoingIPv6 bool) ([]firewall.Requirement, error) {
	var cfg struct {
		Listen     string
		DisableUDP bool `yaml:"disableUDP"`
		Masquerade struct {
			HTTP  string `yaml:"listenHTTP"`
			HTTPS string `yaml:"listenHTTPS"`
		}
		Stats     struct{ Listen string } `yaml:"trafficStats"`
		Outbounds []struct {
			Name   string
			Type   string
			Direct struct{ Mode string }
			HTTP   struct{ URL string }
			Socks5 struct{ Addr string }
		}
	}
	if err := yaml.Unmarshal([]byte(raw), &cfg); err != nil || cfg.Listen == "" {
		return nil, fmt.Errorf("invalid installed Hysteria 2 configuration")
	}
	listeners := []firewall.Listener{{Transport: firewall.UDP, Address: cfg.Listen, Reason: "Installed Hysteria 2 QUIC"}}
	for _, addr := range []string{cfg.Masquerade.HTTP, cfg.Masquerade.HTTPS, cfg.Stats.Listen} {
		if addr != "" {
			listeners = append(listeners, firewall.Listener{Transport: firewall.TCP, Address: addr, Reason: "Installed Hysteria 2 HTTP(S)"})
		}
	}
	flows, err := firewall.ListenerRequirements(listeners, publicIPv6)
	if err != nil {
		return nil, fmt.Errorf("invalid installed Hysteria 2 listener")
	}
	ipv4, ipv6 := len(cfg.Outbounds) == 0, len(cfg.Outbounds) == 0 && outgoingIPv6
	for _, out := range cfg.Outbounds {
		switch out.Type {
		case "hysteria2":
			if out.Name != hyconfig.CascadeOutbound {
				return nil, fmt.Errorf("unknown Hysteria 2 cascade configuration")
			}
			exit, err := InstalledHysteriaCascade(ctx, run, outgoingIPv6)
			if err != nil {
				return nil, err
			}
			flows = append(flows, exit...)
			continue
		case "socks5", "http":
			addr := out.HTTP.URL
			if out.Type == "socks5" {
				addr = out.Socks5.Addr
			}
			upstream, err := HysteriaProxyEndpoint(out.Type, addr, outgoingIPv6)
			if err != nil {
				return nil, err
			}
			flows = append(flows, upstream...)
			if out.Type == "socks5" && !cfg.DisableUDP {
				// The SOCKS server chooses the UDP relay address and port at runtime.
				flows = append(flows, firewall.ProxyEgressRequirements([]firewall.Transport{firewall.UDP}, outgoingIPv6)...)
			}
			continue
		case "direct":
		default:
			return nil, fmt.Errorf("installed Hysteria 2 outbound requires its own transport plan")
		}
		switch out.Direct.Mode {
		case "4":
			ipv4 = true
		case "6":
			ipv6 = true
		case "", "auto", "46", "64":
			ipv4 = true
			ipv6 = ipv6 || outgoingIPv6
		default:
			return nil, fmt.Errorf("invalid installed Hysteria 2 outbound mode")
		}
	}
	transports := []firewall.Transport{firewall.TCP}
	if !cfg.DisableUDP {
		transports = append(transports, firewall.UDP)
	}
	for _, flow := range firewall.ProxyEgressRequirements(transports, ipv6) {
		if flow.Family != firewall.IPv4 || ipv4 {
			flows = append(flows, flow)
		}
	}
	return flows, nil
}
