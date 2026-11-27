package native

import (
	"net"
	"strings"
)

type TCPListener struct{ Host, Port string }

func ParseTCPListeners(inventory string) []TCPListener {
	var result []TCPListener
	for _, line := range strings.Split(inventory, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		host, port := parseListenAddress(fields[3])
		result = append(result, TCPListener{host, port})
	}
	return result
}

func parseListenAddress(address string) (string, string) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		// Some ss versions print wildcard/IPv6 addresses without brackets.
		index := strings.LastIndexByte(address, ':')
		if index < 0 {
			return "", ""
		}
		host, port = address[:index], address[index+1:]
	}
	return strings.Trim(host, "[]"), port
}

func (b TCPListener) Overlaps(a string) bool {
	ah, ap := parseListenAddress(a)
	bh, bp := b.Host, b.Port
	if ap == "" || ap != bp {
		return false
	}
	wildcard := func(host string) bool { return host == "" || host == "*" || host == "::" || host == "0.0.0.0" }
	if wildcard(ah) || wildcard(bh) || ah == bh {
		return true
	}
	aIP, bIP := net.ParseIP(ah), net.ParseIP(bh)
	return aIP == nil || bIP == nil || aIP.Equal(bIP)
}
