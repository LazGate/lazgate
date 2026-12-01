package subscriptions

import (
	"encoding/base64"
	"encoding/json"
	"laz/internal/server/common/model"
	"strings"
)

var happLocalExceptions = []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "127.0.0.0/8", "::1/128", "fc00::/7", "fe80::/10", "169.254.0.0/16", "224.0.0.0/4", "255.255.255.255"}

// happConfig translates the selected client profile without inheriting group rules.
func happConfig(p model.ClientProfile) (string, error) {
	normalized, normalizeErr := p.Config.Normalized()
	if normalizeErr != nil {
		return "", CompatibilityError("Invalid routing profile")
	}
	p.Config = normalized
	if p.Config.Default == model.RouteBlock {
		return "", CompatibilityError("Happ cannot express a blocking fallback")
	}
	sites, ips := []string{}, []string{}
	if len(p.Config.Rules) < len(happLocalExceptions) {
		return "", CompatibilityError("Happ requires explicit local-network exceptions")
	}
	for i, value := range happLocalExceptions {
		r := p.Config.Rules[i]
		expected := model.MatchCIDR
		if !strings.Contains(value, "/") {
			expected = model.MatchIP
		}
		if r.Value != value || r.Action != model.RouteDirect || r.Match != expected {
			return "", CompatibilityError("Happ cannot preserve this rule order")
		}
	}
	for _, r := range p.Config.Rules[len(happLocalExceptions):] {
		if r.Action != model.RouteVPN {
			return "", CompatibilityError("Happ cannot preserve this rule action or order")
		}
		switch r.Match {
		case model.MatchDomain:
			sites = append(sites, "full:"+r.Value)
		case model.MatchSuffix:
			sites = append(sites, "domain:"+r.Value)
		case model.MatchIP, model.MatchCIDR:
			ips = append(ips, r.Value)
		}
	}
	return happConfigFor(p.Name, p.Config.Default == model.RouteVPN, sites, ips), nil
}

func happConfigFor(name string, globalProxy bool, proxySites []string, proxyIPs []string) string {
	if proxySites == nil {
		proxySites = []string{}
	}
	if proxyIPs == nil {
		proxyIPs = []string{}
	}
	global := "false"
	if globalProxy {
		global = "true"
	}
	raw, _ := json.Marshal(map[string]any{
		"Name":              name,
		"GlobalProxy":       global,
		"RemoteDNSType":     "DoH",
		"RemoteDNSDomain":   "https://cloudflare-dns.com/dns-query",
		"RemoteDNSIP":       "1.1.1.1",
		"DomesticDNSType":   "DoH",
		"DomesticDNSDomain": "https://dns.google/dns-query",
		"DomesticDNSIP":     "8.8.8.8",
		"Geoipurl":          "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geoip.dat",
		"Geositeurl":        "https://github.com/Loyalsoldier/v2ray-rules-dat/releases/latest/download/geosite.dat",
		"LastUpdated":       "",
		"DnsHosts": map[string]string{
			"cloudflare-dns.com": "1.1.1.1",
			"dns.google":         "8.8.8.8",
		},
		"DirectSites": []string{},
		"DirectIp": []string{
			"10.0.0.0/8",
			"172.16.0.0/12",
			"192.168.0.0/16",
			"127.0.0.0/8",
			"::1/128",
			"fc00::/7",
			"fe80::/10",
			"169.254.0.0/16",
			"224.0.0.0/4",
			"255.255.255.255",
		},
		"ProxySites":     proxySites,
		"ProxyIp":        proxyIPs,
		"BlockSites":     []string{},
		"BlockIp":        []string{},
		"DomainStrategy": "IPIfNonMatch",
		"FakeDNS":        "false",
	})
	return string(raw)
}

func HappProfileMeta(p model.ClientProfile) (ProfileMeta, error) {
	if p.Client != "happ" || p.Status != model.StatusActive {
		return ProfileMeta{}, CompatibilityError("routing profile is unavailable for this representation")
	}
	config, err := happConfig(p)
	if err != nil {
		return ProfileMeta{}, err
	}
	return ProfileMeta{Title: p.Name, Announce: p.Description, Routing: "happ://routing/onadd/" + base64.StdEncoding.EncodeToString([]byte(config)), Found: true}, nil
}
