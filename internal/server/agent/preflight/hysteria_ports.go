package preflight

import (
	"net"
	"strconv"

	"laz/internal/common/firewall"
	"laz/internal/common/managedweb"
	hyconfig "laz/internal/common/protocol/hysteria/config"
	"laz/internal/server/agent/provisioning"
)

// HysteriaFirewallRequirements includes the HTTPS route that managed Caddy
// publishes even when Hysteria has no masquerade listeners.
func HysteriaFirewallRequirements(settings *hyconfig.Config, port int, masqueradeURL string) FirewallRequirements {
	req := FirewallRequirements{
		ProxyTransports: []firewall.Transport{firewall.TCP, firewall.UDP},
		Listeners: []FirewallListener{
			{Transport: firewall.UDP, Address: ":" + strconv.Itoa(port), Reason: "QUIC Hysteria2"},
			{Transport: firewall.TCP, Address: ":" + strconv.Itoa(provisioning.ACMEHTTPPort), Reason: "HTTP-01 ACME"},
		},
		SharedListeners: []FirewallListener{
			{Transport: firewall.TCP, Address: ":" + strconv.Itoa(managedweb.HTTPSPort), Reason: "HTTPS общего Caddy"},
		},
	}
	masquerade := hyconfig.Defaults().Masquerade
	if settings != nil {
		masquerade = settings.Masquerade
	} else if masqueradeURL != "" {
		masquerade.Type = "proxy"
	}
	httpAddress, httpsAddress, _ := masquerade.WebListeners()
	for _, address := range []string{httpAddress, httpsAddress} {
		if address != "" {
			req.Listeners = append(req.Listeners, FirewallListener{Transport: firewall.TCP, Address: address, Reason: "HTTP/HTTPS маскировка Hysteria2"})
		}
	}
	return req
}

func HysteriaPorts(c *hyconfig.Config, port int) []Port {
	ports := []Port{{"udp", port, "endpoint_port"}}
	if c == nil || c.Masquerade.Type == "off" || c.Masquerade.WebMode != "manual" {
		return ports
	}
	for _, v := range []struct{ field, address string }{{"settings.masquerade.listenHTTP", c.Masquerade.ListenHTTP}, {"settings.masquerade.listenHTTPS", c.Masquerade.ListenHTTPS}} {
		if v.address == "" {
			continue
		}
		_, number, err := net.SplitHostPort(v.address)
		if err != nil {
			continue
		}
		n, err := strconv.Atoi(number)
		if err == nil {
			ports = append(ports, Port{"tcp", n, v.field})
		}
	}
	return ports
}

func HysteriaPort(c hyconfig.Config, field string, port int) hyconfig.Config {
	replace := func(address string) string {
		host, _, _ := net.SplitHostPort(address)
		return net.JoinHostPort(host, strconv.Itoa(port))
	}
	switch field {
	case "endpoint_port":
		c.ListenPort = port
	case "settings.masquerade.listenHTTP":
		c.Masquerade.ListenHTTP = replace(c.Masquerade.ListenHTTP)
	case "settings.masquerade.listenHTTPS":
		c.Masquerade.ListenHTTPS = replace(c.Masquerade.ListenHTTPS)
	}
	return c
}
