package preflight

import (
	hyconfig "laz/internal/common/protocol/hysteria/config"
	"net"
	"strconv"
)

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
