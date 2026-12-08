package subscriptions

import (
	"net/netip"
	"net/url"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// Schema pinned and checked against sing-box 1.12.0. No legacy DNS servers,
// block outbound, FakeDNS, or server congestion-control limits are emitted.
type singBoxAdapter struct{}

func (singBoxAdapter) Compatible(enabled bool, obfs string) error {
	if !enabled || obfs == "salamander" {
		return nil
	}
	if obfs == "gecko" {
		return CompatibilityError("Gecko is not supported by this client adapter; use Hysteria URI")
	}
	return CompatibilityError("unsupported Hysteria obfuscation")
}
func (a singBoxAdapter) ImportURL(subscription string) string {
	return a.NamedImportURL(subscription, "")
}
func (singBoxAdapter) NamedImportURL(subscription, name string) string {
	return (&url.URL{Scheme: "sing-box", Host: "import-remote-profile", RawQuery: url.Values{"url": {subscription}}.Encode(), Fragment: name}).String()
}
func (singBoxAdapter) Headers(Export) map[string]string { return map[string]string{} }

type singBoxRule struct {
	Domain       []string `json:"domain,omitempty"`
	DomainSuffix []string `json:"domain_suffix,omitempty"`
	IPCIDR       []string `json:"ip_cidr,omitempty"`
	Port         []int    `json:"port,omitempty"`
	Action       string   `json:"action"`
	Outbound     string   `json:"outbound,omitempty"`
}
type singBoxTLS struct {
	Enabled    bool   `json:"enabled"`
	ServerName string `json:"server_name"`
}
type singBoxObfs struct {
	Type     string `json:"type"`
	Password string `json:"password"`
}
type singBoxOutbound struct {
	Outbounds      []string     `json:"outbounds,omitempty"`
	Default        string       `json:"default,omitempty"`
	Type           string       `json:"type"`
	Tag            string       `json:"tag"`
	Server         string       `json:"server,omitempty"`
	ServerPort     int          `json:"server_port,omitempty"`
	Password       string       `json:"password,omitempty"`
	TLS            *singBoxTLS  `json:"tls,omitempty"`
	Obfs           *singBoxObfs `json:"obfs,omitempty"`
	DomainResolver string       `json:"domain_resolver,omitempty"`
}
type singBoxDNSServer struct {
	Type   string     `json:"type"`
	Tag    string     `json:"tag"`
	Server string     `json:"server"`
	TLS    singBoxTLS `json:"tls"`
	Path   string     `json:"path"`
	Detour string     `json:"detour,omitempty"`
}
type singBoxDNSRule struct {
	Domain       []string `json:"domain,omitempty"`
	DomainSuffix []string `json:"domain_suffix,omitempty"`
	Action       string   `json:"action"`
	Server       string   `json:"server"`
}
type singBoxConfig struct {
	DNS struct {
		Rules          []singBoxDNSRule   `json:"rules,omitempty"`
		Servers        []singBoxDNSServer `json:"servers"`
		Final          string             `json:"final"`
		ReverseMapping bool               `json:"reverse_mapping"`
	} `json:"dns"`
	Inbounds []struct {
		Type        string   `json:"type"`
		Tag         string   `json:"tag"`
		Address     []string `json:"address"`
		AutoRoute   bool     `json:"auto_route"`
		StrictRoute bool     `json:"strict_route"`
	} `json:"inbounds"`
	Outbounds []singBoxOutbound `json:"outbounds"`
	Route     struct {
		Rules                 []singBoxRule `json:"rules"`
		Final                 string        `json:"final"`
		AutoDetectInterface   bool          `json:"auto_detect_interface"`
		DefaultDomainResolver string        `json:"default_domain_resolver"`
	} `json:"route"`
}

func singBoxRoutingRule(r model.RoutingRule) singBoxRule {
	out := singBoxRule{Action: "route", Outbound: string(r.Action)}
	if r.Action == model.RouteBlock {
		out.Action = "reject"
		out.Outbound = ""
	}
	switch r.Match {
	case model.MatchDomain:
		out.Domain = []string{r.Value}
	case model.MatchSuffix:
		out.DomainSuffix = []string{r.Value}
	case model.MatchCIDR:
		out.IPCIDR = []string{r.Value}
	case model.MatchIP:
		ip, _ := netip.ParseAddr(r.Value)
		out.IPCIDR = []string{netip.PrefixFrom(ip, ip.BitLen()).String()}
	}
	return out
}
func (singBoxAdapter) Build(out *Export, node model.Hysteria2NodeConfig, id util.UUID, password string, p model.ClientProfile) error {
	normalized, normalizeErr := p.Config.Normalized()
	if normalizeErr != nil {
		return CompatibilityError("Invalid routing profile")
	}
	p.Config = normalized
	vpn, err := hysteriaSingBoxOutbound(node, id, password)
	if err != nil {
		return err
	}
	var c singBoxConfig
	c.DNS.Servers = []singBoxDNSServer{
		{Type: "https", Tag: "bootstrap", Server: "8.8.8.8", Path: "/dns-query", TLS: singBoxTLS{true, "dns.google"}},
		{Type: "https", Tag: "remote", Server: "1.1.1.1", Path: "/dns-query", TLS: singBoxTLS{true, "cloudflare-dns.com"}, Detour: "vpn"},
	}
	c.DNS.Final = "bootstrap"
	if p.Config.Default == model.RouteVPN {
		c.DNS.Final = "remote"
	}
	// Resolver selection does not reject answers: packet routing below remains
	// authoritative for overlapping domain/IP rules and blocking.
	for _, r := range p.Config.Rules {
		if r.Match != model.MatchDomain && r.Match != model.MatchSuffix {
			continue
		}
		rule := singBoxDNSRule{Action: "route", Server: "bootstrap"}
		if r.Action == model.RouteVPN {
			rule.Server = "remote"
		}
		if r.Match == model.MatchDomain {
			rule.Domain = []string{r.Value}
		} else {
			rule.DomainSuffix = []string{r.Value}
		}
		c.DNS.Rules = append(c.DNS.Rules, rule)
	}
	c.DNS.ReverseMapping = true
	c.Inbounds = append(c.Inbounds, struct {
		Type        string   `json:"type"`
		Tag         string   `json:"tag"`
		Address     []string `json:"address"`
		AutoRoute   bool     `json:"auto_route"`
		StrictRoute bool     `json:"strict_route"`
	}{"tun", "tun-in", []string{"172.19.0.1/30", "fdfe:dcba:9876::1/126"}, true, true})
	vpn.DomainResolver = "bootstrap"
	c.Outbounds = []singBoxOutbound{vpn, {Type: "direct", Tag: "direct"}}
	c.Route.AutoDetectInterface = true
	c.Route.DefaultDomainResolver = "bootstrap"
	// DNS interception and passive sniffing retain domain names without changing
	// destinations. Resolve before ordered IP rules, matching IPIfNonMatch intent.
	c.Route.Rules = []singBoxRule{{Action: "sniff"}, {Port: []int{53}, Action: "hijack-dns"}, {Action: "resolve"}}
	for _, r := range p.Config.Rules {
		c.Route.Rules = append(c.Route.Rules, singBoxRoutingRule(r))
	}
	c.Route.Final = string(p.Config.Default)
	if p.Config.Default == model.RouteBlock {
		c.Route.Rules = append(c.Route.Rules, singBoxRule{Action: "reject"})
		c.Route.Final = "direct" // mandatory valid outbound; terminal reject handles fallback
	}
	out.ProfileMeta = ProfileMeta{Title: p.Name, Announce: p.Description, Found: true}
	return out.setDocument(c, "application/json")
}
