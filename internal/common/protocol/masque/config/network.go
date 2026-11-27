package config

import (
	"encoding/base64"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

const NetworkScriptPath = "/usr/local/libexec/lazgate-masque-network"

func NetworkInstallScript(c Config, ipv6 bool) (string, error) {
	if err := Validate(c); err != nil {
		return "", err
	}
	var s strings.Builder
	s.WriteString("#!/bin/sh\nset -eu\ncase ${1:-prepare} in\nprepare)\n")
	if c.IP.Enabled {
		s.WriteString("test -c /dev/net/tun\nsysctl -w net.ipv4.ip_forward=1\n")
		if ipv6 {
			s.WriteString("sysctl -w net.ipv6.conf.all.forwarding=1\n")
		}
	}
	for _, family := range []struct {
		tool, pool string
		v6         bool
	}{{"iptables", c.IP.IPv4Pool, false}, {"ip6tables", c.IP.IPv6Pool, true}} {
		if family.v6 {
			s.WriteString("if test -f /proc/net/if_inet6 && grep -q . /proc/net/if_inet6; then\n")
		}
		fmt.Fprintf(&s, "tool=%s\n", family.tool)
		s.WriteString(`$tool -w -N LZ_MASQUE_IN 2>/dev/null || $tool -w -S LZ_MASQUE_IN >/dev/null
$tool -w -F LZ_MASQUE_IN
$tool -w -C INPUT -j LZ_MASQUE_IN 2>/dev/null || $tool -w -I INPUT 1 -j LZ_MASQUE_IN
$tool -w -N LZ_MASQUE_FWD 2>/dev/null || $tool -w -S LZ_MASQUE_FWD >/dev/null
$tool -w -F LZ_MASQUE_FWD
$tool -w -C FORWARD -j LZ_MASQUE_FWD 2>/dev/null || $tool -w -I FORWARD 1 -j LZ_MASQUE_FWD
$tool -w -t nat -N LZ_MASQUE_NAT 2>/dev/null || $tool -w -t nat -S LZ_MASQUE_NAT >/dev/null
$tool -w -t nat -F LZ_MASQUE_NAT
$tool -w -t nat -C POSTROUTING -j LZ_MASQUE_NAT 2>/dev/null || $tool -w -t nat -A POSTROUTING -j LZ_MASQUE_NAT
`)
		for _, l := range c.Listeners {
			protocol := "udp"
			if l.Transport == HTTP2 {
				protocol = "tcp"
			}
			fmt.Fprintf(&s, "$tool -w -A LZ_MASQUE_IN -p %s --dport %d -j ACCEPT\n", protocol, l.Port)
		}
		if c.IP.Enabled && (!family.v6 || ipv6) {
			fmt.Fprintf(&s, "$tool -w -A LZ_MASQUE_FWD -i masque0 -s %s -j ACCEPT\n$tool -w -A LZ_MASQUE_FWD -o masque0 -d %s -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT\n$tool -w -t nat -A LZ_MASQUE_NAT -s %s ! -o masque0 -j MASQUERADE\n", family.pool, family.pool, family.pool)
		}
		if family.v6 {
			s.WriteString("fi\n")
		}
	}
	s.WriteString(";;\nroutes)\n")
	if c.IP.Enabled {
		s.WriteString("n=0\nuntil ip link show dev masque0 >/dev/null 2>&1; do n=$((n+1)); test \"$n\" -lt 30; sleep 1; done\n")
		fmt.Fprintf(&s, "ip -4 route replace %s dev masque0\n", c.IP.IPv4Pool)
		if ipv6 {
			fmt.Fprintf(&s, "ip -6 route replace %s dev masque0\n", c.IP.IPv6Pool)
		}
	}
	s.WriteString(";;\n*) exit 2;;\nesac\n")
	return "set -eu\ninstall -d -m 755 /usr/local/libexec\nprintf '%s' '" + base64.StdEncoding.EncodeToString([]byte(s.String())) + "' | base64 -d >" + NetworkScriptPath + ".next\nchmod 700 " + NetworkScriptPath + ".next\nmv -f " + NetworkScriptPath + ".next " + NetworkScriptPath + "\n" + NetworkScriptPath + " prepare\n", nil
}

// NetworkFromNative reconstructs only managed fields from the actual on-disk
// snapshot, so a rollback restores host rules for the old file, not the draft.
func NetworkFromNative(raw []byte) (string, error) {
	var n nativeConfig
	if err := toml.Unmarshal(raw, &n); err != nil {
		return "", err
	}
	c := Defaults()
	c.AuthMode = Basic
	c.ProtectInternal = false
	c.Listeners = nil
	for _, l := range n.Listeners {
		_, text, err := net.SplitHostPort(l.Address)
		if err != nil {
			return "", err
		}
		port, err := strconv.Atoi(text)
		if err != nil {
			return "", err
		}
		c.Listeners = append(c.Listeners, Listener{l.Transport, port})
	}
	c.IP = IP{n.IP.Enabled, n.IP.IPv4Pool, n.IP.IPv6Pool, n.IP.MTU, n.IP.Offload}
	c.QUIC = n.QUIC.QUIC
	c.HTTP2 = n.HTTP2
	return NetworkInstallScript(c, !containsIPv6Deny(n.IP.Deny))
}

func containsIPv6Deny(v []string) bool {
	for _, p := range v {
		if p == "::/0" {
			return true
		}
	}
	return false
}
