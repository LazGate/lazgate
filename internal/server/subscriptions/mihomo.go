package subscriptions

import (
	"laz/internal/common/domainname"
	"net"
	"net/netip"
	"strconv"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// Schema checked against the Mihomo fork bundled with Clash Mi 1.0.33.1905.
// Use peers even for one AWG peer: the shorthand silently installs /0 routes.
type mihomoAdapter struct{ subscriptionAdapter }

func (mihomoAdapter) Compatible(enabled bool, obfs string) error {
	return (singBoxAdapter{}).Compatible(enabled, obfs)
}
func (a mihomoAdapter) Build(out *Export, c model.Hysteria2NodeConfig, id util.UUID, password string, p model.ClientProfile) error {
	host, hostErr := domainname.Host(c.EndpointHost)
	if hostErr != nil || c.EndpointPort < 1 || c.EndpointPort > 65535 {
		return CompatibilityError("Invalid Hysteria endpoint")
	}
	proxy := map[string]any{"name": "vpn", "type": "hysteria2", "server": host, "port": c.EndpointPort, "password": id.String() + ":" + password, "sni": host, "skip-cert-verify": false}
	if c.ObfsEnabled {
		proxy["obfs"], proxy["obfs-password"] = c.ObfsType, c.ObfsPassword
	}
	return renderMihomo(out, proxy, p, true, []string{"https://1.1.1.1/dns-query#vpn"})
}
func (a mihomoAdapter) BuildAmnezia(out *Export, c model.AmneziaWGNodeConfig, m model.AmneziaWGConnectionMaterial, p model.ClientProfile) error {
	params, err := amneziaClientParameters(c, m)
	if err != nil {
		return err
	}
	awg := map[string]any{"version": 3, "jc": c.JC, "jmin": c.JMin, "jmax": c.JMax, "s1": c.S1, "s2": c.S2, "s3": c.S3, "s4": c.S4, "h1": c.H1, "h2": c.H2, "h3": c.H3, "h4": c.H4, "random-trailers": c.RandomTrailers, "disable-cookies": c.DisableCookies}
	for i, v := range []string{c.I1, c.I2, c.I3, c.I4, c.I5} {
		if v != "" {
			awg["i"+strconv.Itoa(i+1)] = v
		}
	}
	if c.HeaderProtectionKey != "" {
		awg["header-protection-key"] = c.HeaderProtectionKey
	}
	for k, v := range params.Extras {
		if v != "" {
			awg[mihomoExtraNames[k]] = v
		}
	}
	proxy := map[string]any{"name": "vpn", "type": "wireguard", "ip": params.IPv4, "private-key": params.PrivateKey, "mtu": params.MTU, "udp": true, "persistent-keepalive": c.PersistentKeepalive, "amnezia-wg-option": awg, "peers": []any{map[string]any{"server": params.Host, "port": c.EndpointPort, "public-key": params.PublicKey, "pre-shared-key": params.PresharedKey, "allowed-ips": params.AllowedIPs}}}
	if params.IPv6 != "" {
		proxy["ipv6"] = params.IPv6
	}
	dns := make([]string, 0, len(params.DNS))
	for _, s := range params.DNS {
		ip, e := netip.ParseAddr(s)
		if e != nil || !params.allows(ip) || (ip.Is6() && !c.OutgoingIPv6) {
			return CompatibilityError("AWG DNS must be an IP address reachable through the saved AllowedIPs; use AmneziaWG native")
		}
		dns = append(dns, "udp://"+net.JoinHostPort(s, "53")+"#vpn")
	}
	return renderMihomo(out, proxy, p, c.OutgoingIPv6, dns)
}

var mihomoExtraNames = map[string]string{"ContentPaddingAddition": "content-padding-addition", "RekeyAfterTime": "rekey-after-time", "RekeyTimeout": "rekey-timeout", "RejectAfterTime": "reject-after-time", "KeepaliveTimeout": "keepalive-timeout", "MaxHandshakeAttempts": "max-handshake-attempts"}

func renderMihomo(out *Export, proxy map[string]any, p model.ClientProfile, ipv6 bool, dns []string) error {
	normalized, normalizeErr := p.Config.Normalized()
	if normalizeErr != nil {
		return CompatibilityError("Invalid routing profile")
	}
	p.Config = normalized
	rules := make([]string, 0, len(p.Config.Rules)+1)
	for _, r := range p.Config.Rules {
		kind, value := "", r.Value
		switch r.Match {
		case model.MatchDomain:
			kind = "DOMAIN"
		case model.MatchSuffix:
			kind = "DOMAIN-SUFFIX"
		case model.MatchCIDR, model.MatchIP:
			var ip netip.Addr
			if r.Match == model.MatchIP {
				ip, _ = netip.ParseAddr(value)
				value = netip.PrefixFrom(ip, ip.BitLen()).String()
			} else {
				prefix, _ := netip.ParsePrefix(value)
				ip = prefix.Addr()
			}
			kind = "IP-CIDR"
			if ip.Is6() {
				kind = "IP-CIDR6"
			}
		}
		rules = append(rules, kind+","+value+","+mihomoAction(r.Action))
	}
	rules = append(rules, "MATCH,"+mihomoAction(p.Config.Default))
	config := map[string]any{
		"mode": "rule", "ipv6": ipv6, "log-level": "warning", "proxies": []any{proxy}, "rules": rules,
		"dns":     map[string]any{"enable": true, "listen": "127.0.0.1:1053", "ipv6": ipv6, "enhanced-mode": "redir-host", "default-nameserver": []string{"1.1.1.1"}, "proxy-server-nameserver": []string{"1.1.1.1"}, "nameserver": dns},
		"tun":     map[string]any{"enable": true, "stack": "gvisor", "auto-route": true, "auto-detect-interface": true, "dns-hijack": []string{"any:53", "tcp://any:53"}},
		"sniffer": map[string]any{"enable": true, "override-destination": false, "sniff": map[string]any{"HTTP": map[string]any{"ports": []int{80, 8080}}, "TLS": map[string]any{"ports": []int{443}}, "QUIC": map[string]any{"ports": []int{443}}}},
	}
	out.ProfileMeta = ProfileMeta{Title: p.Name, Announce: p.Description, Found: true}
	return out.setDocument(config, "application/yaml")
}
func mihomoAction(a model.RouteAction) string {
	switch a {
	case model.RouteDirect:
		return "DIRECT"
	case model.RouteBlock:
		return "REJECT"
	default:
		return "vpn"
	}
}
