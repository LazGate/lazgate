package subscriptions

import (
	"encoding/base64"
	"encoding/json"
	"laz/internal/common/domainname"
	"net/netip"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// V2Box's Custom JSON subscription format is an array of complete Xray
// configurations. This schema is pinned to Xray 26.7.28 (V2Box Apple 10.1.8+).
// The app supplies the OS VPN interface; the custom core config exposes SOCKS.
type v2boxJSONAdapter struct{}

func (v2boxJSONAdapter) Compatible(enabled bool, obfs string) error {
	if !enabled || obfs == "salamander" {
		return nil
	}
	if obfs == "gecko" {
		return CompatibilityError("Gecko is not supported by this client adapter; use Hysteria URI")
	}
	return CompatibilityError("unsupported Hysteria obfuscation")
}
func (v2boxJSONAdapter) ImportURL(subscription string) string {
	return (uriAdapter{client: "v2box"}).ImportURL(subscription)
}
func (v2boxJSONAdapter) Headers(out Export) map[string]string {
	h := map[string]string{}
	h["profile-title"] = "base64:" + base64.StdEncoding.EncodeToString([]byte(out.Name+" · "+out.ProfileMeta.Title))
	if out.ProfileMeta.Announce != "" {
		h["announce"] = "base64:" + base64.StdEncoding.EncodeToString([]byte(out.ProfileMeta.Announce))
	}
	return h
}

type xrayRule struct {
	Type        string   `json:"type"`
	Domain      []string `json:"domain,omitempty"`
	IP          []string `json:"ip,omitempty"`
	InboundTag  []string `json:"inboundTag,omitempty"`
	Port        string   `json:"port,omitempty"`
	Network     string   `json:"network,omitempty"`
	OutboundTag string   `json:"outboundTag"`
}
type xrayInbound struct {
	Tag      string `json:"tag"`
	Listen   string `json:"listen"`
	Port     int    `json:"port"`
	Protocol string `json:"protocol"`
	Settings struct {
		Auth string `json:"auth"`
		UDP  bool   `json:"udp"`
	} `json:"settings"`
	Sniffing struct {
		Enabled      bool     `json:"enabled"`
		DestOverride []string `json:"destOverride"`
		RouteOnly    bool     `json:"routeOnly"`
	} `json:"sniffing"`
}
type xrayTLS struct {
	ServerName    string   `json:"serverName"`
	ALPN          []string `json:"alpn"`
	AllowInsecure bool     `json:"allowInsecure"`
}
type xrayHysteria struct {
	Version int    `json:"version"`
	Auth    string `json:"auth"`
}
type xrayMask struct {
	Type     string `json:"type"`
	Settings struct {
		Password string `json:"password"`
	} `json:"settings"`
}
type xrayFinalMask struct {
	UDP []xrayMask `json:"udp"`
}
type xrayStream struct {
	Network   string         `json:"network"`
	Security  string         `json:"security"`
	TLS       xrayTLS        `json:"tlsSettings"`
	Hysteria  xrayHysteria   `json:"hysteriaSettings"`
	FinalMask *xrayFinalMask `json:"finalmask,omitempty"`
	Sockopt   struct {
		DomainStrategy string `json:"domainStrategy"`
	} `json:"sockopt"`
}
type xrayOutbound struct {
	Tag            string          `json:"tag"`
	Protocol       string          `json:"protocol"`
	Settings       json.RawMessage `json:"settings"`
	StreamSettings *xrayStream     `json:"streamSettings,omitempty"`
}
type xrayDNSServer struct {
	Address      string   `json:"address"`
	Domains      []string `json:"domains,omitempty"`
	Tag          string   `json:"tag"`
	SkipFallback bool     `json:"skipFallback,omitempty"`
	FinalQuery   bool     `json:"finalQuery"`
}
type xrayConfig struct {
	Remarks string `json:"remarks"`
	Log     struct {
		LogLevel string `json:"loglevel"`
	} `json:"log"`
	Inbounds  []xrayInbound  `json:"inbounds"`
	Outbounds []xrayOutbound `json:"outbounds"`
	DNS       struct {
		Hosts                  map[string]string `json:"hosts"`
		Servers                []xrayDNSServer   `json:"servers"`
		QueryStrategy          string            `json:"queryStrategy"`
		DisableFallbackIfMatch bool              `json:"disableFallbackIfMatch"`
	} `json:"dns"`
	Routing struct {
		DomainStrategy string     `json:"domainStrategy"`
		Rules          []xrayRule `json:"rules"`
	} `json:"routing"`
}

func xrayRoutingRule(r model.RoutingRule) xrayRule {
	rule := xrayRule{Type: "field", OutboundTag: string(r.Action)}
	switch r.Match {
	case model.MatchDomain:
		rule.Domain = []string{"full:" + r.Value}
	case model.MatchSuffix:
		rule.Domain = []string{"domain:" + r.Value}
	case model.MatchIP, model.MatchCIDR:
		rule.IP = []string{r.Value}
	}
	return rule
}
func (v2boxJSONAdapter) Build(out *Export, node model.Hysteria2NodeConfig, id util.UUID, password string, p model.ClientProfile) error {
	normalized, normalizeErr := p.Config.Normalized()
	if normalizeErr != nil {
		return CompatibilityError("Invalid routing profile")
	}
	p.Config = normalized
	host, hostErr := domainname.Host(node.EndpointHost)
	if hostErr != nil || node.EndpointPort < 1 || node.EndpointPort > 65535 {
		return CompatibilityError("Invalid Hysteria endpoint")
	}
	var c xrayConfig
	c.Remarks = out.Name + " · " + p.Name
	c.Log.LogLevel = "warning"
	inbound := xrayInbound{Tag: "socks-in", Listen: "127.0.0.1", Port: 10808, Protocol: "socks"}
	inbound.Settings.Auth = "noauth"
	inbound.Settings.UDP = true
	inbound.Sniffing.Enabled = true
	inbound.Sniffing.DestOverride = []string{"http", "tls", "quic"}
	inbound.Sniffing.RouteOnly = true
	c.Inbounds = []xrayInbound{inbound}
	endpoint, _ := json.Marshal(struct {
		Version int    `json:"version"`
		Address string `json:"address"`
		Port    int    `json:"port"`
	}{2, host, node.EndpointPort})
	stream := &xrayStream{Network: "hysteria", Security: "tls", TLS: xrayTLS{ServerName: host, ALPN: []string{"h3"}}, Hysteria: xrayHysteria{Version: 2, Auth: id.String() + ":" + password}}
	stream.Sockopt.DomainStrategy = "UseIP"
	if node.ObfsEnabled {
		mask := xrayMask{Type: "salamander"}
		mask.Settings.Password = node.ObfsPassword
		stream.FinalMask = &xrayFinalMask{UDP: []xrayMask{mask}}
	}
	c.Outbounds = []xrayOutbound{
		{Tag: "vpn", Protocol: "hysteria", Settings: endpoint, StreamSettings: stream},
		{Tag: "direct", Protocol: "freedom", Settings: json.RawMessage(`{"domainStrategy":"UseIP"}`)},
		{Tag: "block", Protocol: "blackhole", Settings: json.RawMessage(`{}`)},
		{Tag: "dns-out", Protocol: "dns", Settings: json.RawMessage(`{}`)},
	}
	c.DNS.Hosts = map[string]string{"dns.google": "8.8.8.8", "cloudflare-dns.com": "1.1.1.1"}
	c.DNS.QueryStrategy = "UseIP"
	c.DNS.DisableFallbackIfMatch = true
	if _, err := netip.ParseAddr(host); err != nil {
		c.DNS.Servers = append(c.DNS.Servers, xrayDNSServer{Address: "https://dns.google/dns-query", Domains: []string{"full:" + host}, Tag: "dns-bootstrap", SkipFallback: true, FinalQuery: true})
	}
	for _, r := range p.Config.Rules {
		if r.Match != model.MatchDomain && r.Match != model.MatchSuffix {
			continue
		}
		server := xrayDNSServer{Address: "https://dns.google/dns-query", Tag: "dns-direct", SkipFallback: true, FinalQuery: true, Domains: xrayRoutingRule(r).Domain}
		if r.Action == model.RouteVPN {
			server.Address = "https://cloudflare-dns.com/dns-query"
			server.Tag = "dns-vpn"
		}
		c.DNS.Servers = append(c.DNS.Servers, server)
	}
	fallbackDNS := xrayDNSServer{Address: "https://dns.google/dns-query", Tag: "dns-direct", FinalQuery: true}
	if p.Config.Default == model.RouteVPN {
		fallbackDNS.Address = "https://cloudflare-dns.com/dns-query"
		fallbackDNS.Tag = "dns-vpn"
	}
	c.DNS.Servers = append(c.DNS.Servers, fallbackDNS)
	// IPIfNonMatch would scan domains before earlier IP rules and a catch-all
	// would suppress its second pass. IPOnDemand preserves universal rule order.
	c.Routing.DomainStrategy = "IPOnDemand"
	c.Routing.Rules = []xrayRule{
		{Type: "field", InboundTag: []string{"dns-bootstrap", "dns-direct"}, OutboundTag: "direct"},
		{Type: "field", InboundTag: []string{"dns-vpn"}, OutboundTag: "vpn"},
		{Type: "field", Port: "53", OutboundTag: "dns-out"},
	}
	for _, r := range p.Config.Rules {
		c.Routing.Rules = append(c.Routing.Rules, xrayRoutingRule(r))
	}
	c.Routing.Rules = append(c.Routing.Rules, xrayRule{Type: "field", Network: "tcp,udp", OutboundTag: string(p.Config.Default)})
	body, err := json.MarshalIndent([]xrayConfig{c}, "", "  ")
	if err != nil {
		return err
	}
	out.Body = string(body) + "\n"
	out.ContentType = "application/json"
	out.ProfileMeta = ProfileMeta{Title: p.Name, Announce: p.Description, Found: true}
	return nil
}
