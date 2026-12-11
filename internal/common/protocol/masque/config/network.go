package config

import (
	"encoding/base64"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"

	"laz/internal/common/firewall"
)

const NetworkScriptPath = "/usr/local/libexec/lazgate-masque-network"

// UFWListenerMarker identifies installations whose public listeners use the
// UFW lifecycle. Agent regenerations must preserve that choice.
const UFWListenerMarker = "/etc/masque/.lazgate-ufw-listeners"

func NetworkInstallScript(c Config, ipv6 bool) (string, error) {
	if err := Validate(c); err != nil {
		return "", err
	}
	var s strings.Builder
	s.WriteString("#!/bin/sh\nset -eu\ncase ${1:-prepare} in\nprepare)\n")
	s.WriteString("if test -e " + UFWListenerMarker + " || test -L " + UFWListenerMarker + "; then\n")
	s.WriteString("test ! -L " + UFWListenerMarker + "\n")
	s.WriteString("test \"$(stat -c '%u:%a' " + UFWListenerMarker + ")\" = 0:600\n")
	s.WriteString(firewall.InspectUFWRuntime)
	s.WriteString("test \"$ufw_state\" != absent || { echo 'Managed MASQUE requires UFW to remain installed' >&2; exit 1; }\n")
	s.WriteString("managed=yes\nelse\n")
	s.WriteString(firewall.InspectUFWRuntime)
	s.WriteString("test \"$ufw_state\" != active || { echo 'MASQUE with active UFW requires a clean LazGate VPN installation' >&2; exit 1; }\n")
	s.WriteString("managed=no\nfi\n")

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
		s.WriteString(`if test "$managed" = no; then
$tool -w -N LZ_MASQUE_IN 2>/dev/null || $tool -w -S LZ_MASQUE_IN >/dev/null
$tool -w -F LZ_MASQUE_IN
$tool -w -C INPUT -j LZ_MASQUE_IN 2>/dev/null || $tool -w -I INPUT 1 -j LZ_MASQUE_IN
$tool -w -N LZ_MASQUE_FWD 2>/dev/null || $tool -w -S LZ_MASQUE_FWD >/dev/null
$tool -w -F LZ_MASQUE_FWD
$tool -w -C FORWARD -j LZ_MASQUE_FWD 2>/dev/null || $tool -w -I FORWARD 1 -j LZ_MASQUE_FWD
`)
		for _, l := range c.Listeners {
			protocol := "udp"
			if l.Transport == HTTP2 {
				protocol = "tcp"
			}
			fmt.Fprintf(&s, "$tool -w -A LZ_MASQUE_IN -p %s --dport %d -j ACCEPT\n", protocol, l.Port)
		}
		if c.IP.Enabled && (!family.v6 || ipv6) {
			fmt.Fprintf(&s, "$tool -w -A LZ_MASQUE_FWD -i masque0 -s %s -j ACCEPT\n$tool -w -A LZ_MASQUE_FWD -o masque0 -d %s -m conntrack --ctstate RELATED,ESTABLISHED -j ACCEPT\n", family.pool, family.pool)
		}
		s.WriteString("fi\n")
		if c.IP.Enabled && (!family.v6 || ipv6) {
			fmt.Fprintf(&s, `"$tool"-restore --wait 10 --noflush <<'LAZGATE_MASQUE_NAT'
*nat
:LZ_MASQUE_NAT - [0:0]
-F LZ_MASQUE_NAT
-A LZ_MASQUE_NAT -s %s ! -o masque0 -j MASQUERADE
COMMIT
LAZGATE_MASQUE_NAT
$tool -w -t nat -C POSTROUTING -j LZ_MASQUE_NAT 2>/dev/null || $tool -w -t nat -A POSTROUTING -j LZ_MASQUE_NAT
`, family.pool)
		} else {
			s.WriteString(`if $tool -w -t nat -S LZ_MASQUE_NAT >/dev/null 2>&1; then
 if $tool -w -t nat -C POSTROUTING -j LZ_MASQUE_NAT 2>/dev/null; then
  $tool -w -t nat -D POSTROUTING -j LZ_MASQUE_NAT
 fi
 $tool -w -t nat -F LZ_MASQUE_NAT
 $tool -w -t nat -X LZ_MASQUE_NAT
fi
`)
		}

		if family.v6 {
			s.WriteString("fi\n")
		}
	}
	s.WriteString(";;\nroutes)\n")
	if c.IP.Enabled {
		// The server creates the TUN before bringing it up. Wait for the
		// kernel to accept the routes so ExecStartPost cannot race startup.
		s.WriteString("install_routes() {\n")
		fmt.Fprintf(&s, "ip -4 route replace %s dev masque0", c.IP.IPv4Pool)
		if ipv6 {
			fmt.Fprintf(&s, " &&\nip -6 route replace %s dev masque0", c.IP.IPv6Pool)
		}
		s.WriteString("\n}\n")
		s.WriteString(`n=0
until failure=$(install_routes 2>&1); do
 n=$((n+1))
 if [ "$n" -ge 30 ]; then
  printf '%s\n' 'MASQUE TUN routes did not become ready:' "$failure" >&2
  exit 1
 fi
 sleep 1
done
`)
	}
	s.WriteString(";;\n*) exit 2;;\nesac\n")
	return "set -eu\ninstall -d -m 755 /usr/local/libexec\nprintf '%s' '" + base64.StdEncoding.EncodeToString([]byte(s.String())) + "' | base64 -d >" + NetworkScriptPath + ".next\nchmod 700 " + NetworkScriptPath + ".next\nmv -f " + NetworkScriptPath + ".next " + NetworkScriptPath + "\n" + NetworkScriptPath + " prepare\n", nil
}

// NetworkFromNative reconstructs only managed fields from the actual on-disk
// snapshot, so a rollback restores host rules for the old file, not the draft.
func NetworkFromNative(raw []byte) (string, error) {
	config, ipv6, err := NetworkSettingsFromNative(raw)
	if err != nil {
		return "", err
	}
	return NetworkInstallScript(config, ipv6)
}

// NetworkSettingsFromNative returns only the native listeners and network
// requirements needed to rebuild this installation's network helper.
func NetworkSettingsFromNative(raw []byte) (Config, bool, error) {
	var n nativeConfig
	if err := toml.Unmarshal(raw, &n); err != nil {
		return Config{}, false, err
	}
	c := Defaults()
	c.AuthMode = Basic
	c.ProtectInternal = false
	c.Listeners = nil
	for _, l := range n.Listeners {
		_, text, err := net.SplitHostPort(l.Address)
		if err != nil {
			return Config{}, false, err
		}
		port, err := strconv.Atoi(text)
		if err != nil {
			return Config{}, false, err
		}
		c.Listeners = append(c.Listeners, Listener{l.Transport, port})
	}
	c.IP = IP{n.IP.Enabled, n.IP.IPv4Pool, n.IP.IPv6Pool, n.IP.MTU, n.IP.Offload}
	c.QUIC = n.QUIC.QUIC
	c.HTTP2 = n.HTTP2
	return c, !containsIPv6Deny(n.IP.Deny), Validate(c)
}

func containsIPv6Deny(v []string) bool {
	for _, p := range v {
		if p == "::/0" {
			return true
		}
	}
	return false
}

// InstalledFirewallRequirements reads the bind addresses, proxy switches and
// tunnel pools of the running installation from its native configuration.
func InstalledFirewallRequirements(raw []byte) ([]firewall.Requirement, []netip.Prefix, error) {
	var n nativeConfig
	if err := toml.Unmarshal(raw, &n); err != nil {
		return nil, nil, err
	}
	if len(n.Listeners) == 0 {
		return nil, nil, fmt.Errorf("MASQUE has no configured listeners")
	}
	var flows []firewall.Requirement
	for _, l := range n.Listeners {
		bind, err := netip.ParseAddrPort(l.Address)
		if err != nil || bind.Port() == 0 || bind.Addr().Zone() != "" {
			return nil, nil, fmt.Errorf("invalid MASQUE listener address")
		}
		transport := firewall.TCP
		switch l.Transport {
		case HTTP2:
		case HTTP3:
			transport = firewall.UDP
		default:
			return nil, nil, fmt.Errorf("unknown MASQUE listener transport")
		}
		addr := bind.Addr().Unmap()
		if addr.IsLoopback() {
			continue
		}
		f := firewall.Flow{Direction: firewall.Incoming, Transport: transport, Port: bind.Port(), Family: firewall.IPv4}
		if addr.Is6() {
			f.Family = firewall.IPv6
		}
		if !addr.IsUnspecified() {
			f.Destination = netip.PrefixFrom(addr, addr.BitLen())
		}
		flows = append(flows, firewall.Requirement{Flow: f, Reason: "Installed MASQUE listener"})
	}
	for _, p := range []struct {
		transport firewall.Transport
		proxy     nativeProxy
	}{{firewall.TCP, n.TCP}, {firewall.UDP, n.UDP}} {
		if p.proxy.Enabled {
			flows = append(flows, firewall.ProxyEgressRequirements([]firewall.Transport{p.transport}, !containsIPv6Deny(p.proxy.Deny))...)
		}
	}
	var pools []netip.Prefix
	if n.IP.Enabled {
		if n.IP.Name != "masque0" {
			return nil, nil, fmt.Errorf("unexpected MASQUE tunnel interface")
		}
		for index, raw := range []string{n.IP.IPv4Pool, n.IP.IPv6Pool} {
			if index == 1 && containsIPv6Deny(n.IP.Deny) {
				continue
			}
			p, err := netip.ParsePrefix(raw)
			if err != nil || p.Addr().Is4() != (index == 0) || p != p.Masked() || !privatePool(p) {
				return nil, nil, fmt.Errorf("invalid installed MASQUE tunnel pool")
			}
			pools = append(pools, p)
		}
	}
	return flows, pools, nil
}

// VerificationEndpoint is derived from the native listener, not from client credentials.
type VerificationEndpoint struct {
	Address         netip.AddrPort
	Transport       Transport
	Authenticate    bool
	Mode            AuthMode
	CertificatePath string
}

func InstalledVerificationEndpoint(raw []byte) (VerificationEndpoint, error) {
	var n nativeConfig
	if err := toml.Unmarshal(raw, &n); err != nil {
		return VerificationEndpoint{}, err
	}
	if len(n.Listeners) == 0 {
		return VerificationEndpoint{}, fmt.Errorf("missing MASQUE verification listener")
	}
	l := n.Listeners[0]
	ap, err := netip.ParseAddrPort(l.Address)
	if err != nil || ap.Port() == 0 {
		return VerificationEndpoint{}, fmt.Errorf("invalid MASQUE verification listener")
	}
	if ap.Addr().IsUnspecified() {
		ip := netip.MustParseAddr("127.0.0.1")
		if ap.Addr().Is6() {
			ip = netip.IPv6Loopback()
		}
		ap = netip.AddrPortFrom(ip, ap.Port())
	}
	return VerificationEndpoint{Address: ap, Transport: l.Transport, Authenticate: l.Auth.Enabled, Mode: l.Auth.Mode, CertificatePath: n.TLS.CertificatePath}, nil
}
