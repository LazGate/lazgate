package config

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
	"laz/internal/common/country"
	"laz/internal/common/protocol/cascade"
	"laz/internal/common/protocol/netpolicy"
	"laz/internal/common/util"
)

const (
	tunnelGroup = "managed-hy2-exit"
	GeoFile     = "/etc/shoes/geoip.dat"
)

type Tunnel struct {
	Host       string         `json:"host"`
	Port       uint16         `json:"port"`
	ID         util.UUID      `json:"id"`
	Password   string         `json:"password"`
	Salamander string         `json:"salamander,omitempty"`
	UDP        bool           `json:"udp_enabled"`
	Policy     cascade.Policy `json:"policy"`
}
type Upstream struct {
	URL        string  `json:"url" yaml:"url"`
	ServerName string  `json:"server_name,omitempty" yaml:"server_name,omitempty"`
	Bootstrap  string  `json:"bootstrap_url,omitempty" yaml:"bootstrap_url,omitempty"`
	Strategy   string  `json:"ip_strategy,omitempty" yaml:"ip_strategy,omitempty"`
	Timeout    *uint32 `json:"timeout_secs,omitempty" yaml:"timeout_secs,omitempty"`
	Connect    *uint32 `json:"connect_timeout_secs,omitempty" yaml:"connect_timeout_secs,omitempty"`
	Attempts   *uint32 `json:"attempts,omitempty" yaml:"attempts,omitempty"`
	Cache      *uint32 `json:"native_cache_secs,omitempty" yaml:"native_cache_secs,omitempty"`
}

func (u Upstream) valid() bool {
	switch u.Strategy {
	case "", "ipv4_only", "ipv6_only", "ipv4_and_ipv6", "ipv4_then_ipv6", "ipv6_then_ipv4":
	default:
		return false
	}
	if u.Attempts != nil && *u.Attempts == 0 {
		return false
	}
	if u.URL == "system" {
		return u.ServerName == "" && u.Bootstrap == "" && u.Connect == nil && u.Strategy == "" && u.Attempts == nil
	}
	v, err := url.Parse(u.URL)
	if err != nil || u.Cache != nil || v.User != nil || strings.ContainsAny(u.URL, "?#") || strings.HasSuffix(v.Host, ":") || v.Hostname() == "" {
		return false
	}
	if port := v.Port(); port != "" {
		n, e := strconv.ParseUint(port, 10, 16)
		if e != nil || n == 0 {
			return false
		}
	}
	switch v.Scheme {
	case "udp", "tcp":
		if u.ServerName != "" || v.Path != "" {
			return false
		}
	case "tls", "https":
		if v.Scheme == "tls" && v.Path != "" {
			return false
		}
		if u.ServerName != "" && !validDomain(u.ServerName) {
			return false
		}
	default:
		return false
	}
	if u.Bootstrap != "" && u.Bootstrap != "system" {
		b, err := url.Parse(u.Bootstrap)
		if err != nil || net.ParseIP(b.Hostname()) == nil || !(Upstream{URL: u.Bootstrap}).valid() {
			return false
		}
	}
	return net.ParseIP(v.Hostname()) != nil || validDomain(v.Hostname())
}

var errFragment = errors.New("invalid or unsupported Shoes YAML fragment")

func fragment(raw string, groups bool) ([]fields, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	dec := yaml.NewDecoder(strings.NewReader(raw))
	var doc yaml.Node
	if dec.Decode(&doc) != nil || len(doc.Content) != 1 || doc.Content[0].Kind != yaml.SequenceNode || dec.Decode(new(yaml.Node)) != io.EOF {
		return nil, errFragment
	}
	if !inline(doc.Content[0], 0) {
		return nil, errFragment
	}
	var items []fields
	if doc.Decode(&items) != nil {
		return nil, errFragment
	}
	seen := map[string]bool{}
	for _, v := range items {
		if groups {
			name, ok := v["client_group"].(string)
			if !ok || !label.MatchString(name) || name == "direct" || name == tunnelGroup || seen[name] || v["client_chains"] == nil {
				return nil, errFragment
			}
			seen[name] = true
			for k := range v {
				switch k {
				case "client_group", "client_chains", "type", "default":
				default:
					return nil, errFragment
				}
			}
		} else {
			if (v["masks"] == nil) == (v["conditions"] == nil) {
				return nil, errFragment
			}
			for k := range v {
				switch k {
				case "masks", "conditions", "action", "client_chain", "client_chains", "no_resolve":
				default:
					return nil, errFragment
				}
			}
			if a, ok := v["action"]; ok && a != "allow" && a != "block" {
				return nil, errFragment
			}
		}
	}
	return items, nil
}

// Walk the original nodes before decoding. Aliases, merges, paths, loader
// references, overrides and embedded management sections are never expanded.
func inline(n *yaml.Node, depth int) bool {
	if depth > 40 || n.Anchor != "" || n.Alias != nil {
		return false
	}
	switch n.Kind {
	case yaml.MappingNode:
		seen := map[string]bool{}
		for j := 0; j < len(n.Content); j += 2 {
			k := n.Content[j]
			if k.ShortTag() != "!!str" || k.Anchor != "" || seen[k.Value] {
				return false
			}
			seen[k.Value] = true
			switch strings.ToLower(k.Value) {
			case "path", "url", "file", "files", "source", "sources", "rule_source_group", "rule_group", "global_settings", "management", "control", "certificate_source", "cert", "key", "ca_cert", "ca_certs", "client_ca_certs", "client_key", "client_cert", "server_key", "pem", "override_address", "listen", "listener", "servers", "dns_group", "rule_cache_dir", "include", "<<":
				return false
			}
			if !inline(n.Content[j+1], depth+1) {
				return false
			}
		}
	case yaml.SequenceNode:
		for _, child := range n.Content {
			if !inline(child, depth+1) {
				return false
			}
		}
	case yaml.ScalarNode:
		switch n.ShortTag() {
		case "!!bool", "!!int", "!!float", "!!str":
		default:
			return false
		}
		v := strings.ToLower(strings.TrimSpace(n.Value))
		if v == tunnelGroup || strings.Contains(v, "://") || strings.HasPrefix(v, "/") || strings.HasPrefix(v, ".") && strings.Contains(v, "/") {
			return false
		}
		for _, suffix := range []string{".yaml", ".yml", ".dat", ".srs", ".txt", ".json", ".mrs"} {
			if strings.HasSuffix(v, suffix) {
				return false
			}
		}
	default:
		return false
	}
	return true
}

func (s Settings) geo(codes []string) (fields, error) {
	masks := make([]fields, 0, len(codes))
	for _, code := range codes {
		if !country.Valid(code) || strings.ToUpper(code) != code {
			return nil, errSettings
		}
		path := s.geoFile
		if path == "" {
			path = GeoFile
		}
		masks = append(masks, fields{"path": path, "format": "geoip_dat", "code": code})
	}
	return fields{"masks": masks}, nil
}

func (s Settings) routing() ([]fields, []fields, error) {
	groups, err := fragment(s.OutboundYAML, true)
	if err != nil {
		return nil, nil, err
	}
	// Legacy masks treat both /0 forms as universal. Typed IP conditions
	// preserve the address family for generated blocks and cascade routes.
	rules := []fields{{"conditions": fields{"ip_cidr": netpolicy.InternalNetworks()}, "action": "block"}}
	if s.IPv4Only {
		rules = append(rules, fields{"conditions": fields{"ip_cidr": []string{"::/0"}}, "action": "block"})
	}
	if len(s.BlockedCountries) > 0 {
		m, err := s.geo(s.BlockedCountries)
		if err != nil {
			return nil, nil, err
		}
		m["action"] = "block"
		rules = append(rules, m)
	}
	acl, err := fragment(s.ACLYAML, false)
	if err != nil {
		return nil, nil, err
	}
	rules = append(rules, acl...)
	finish := cascade.Direct
	if t := s.Tunnel; t != nil {
		if !util.PublicDomain(t.Host) || t.Port == 0 || t.ID.IsZero() || t.Password == "" || t.Salamander != "" && len(t.Salamander) < 4 {
			return nil, nil, errSettings
		}
		proto := fields{"type": "hysteria2", "password": t.ID.String() + ":" + t.Password, "udp_enabled": t.UDP, "congestion": fields{"algorithm": "abcgh", "stream_policy": "adaptive"}}
		if t.Salamander != "" {
			proto["obfs"] = fields{"type": "salamander", "password": t.Salamander}
		}
		for key, value := range s.Client {
			proto[key] = value
		}
		client := fields{"address": net.JoinHostPort(t.Host, fmt.Sprint(t.Port)), "transport": "quic", "quic_settings": fields{"verify": true, "sni_hostname": t.Host, "alpn_protocols": []string{"h3"}}, "protocol": proto}
		groups = append(groups, fields{"client_group": tunnelGroup, "client_chains": []fields{client}})
		for _, r := range t.Policy.Rules {
			if len(r.Values) == 0 {
				return nil, nil, errSettings
			}
			var rule fields
			switch r.Kind {
			case cascade.Network:
				cidrs := make([]string, 0, len(r.Values))
				for _, v := range r.Values {
					prefix, e := netip.ParsePrefix(v)
					if e != nil {
						addr, err := netip.ParseAddr(v)
						if err != nil || addr.Zone() != "" {
							return nil, nil, errSettings
						}
						prefix = netip.PrefixFrom(addr, addr.BitLen())
					}
					if prefix.Addr().Is4In6() {
						return nil, nil, errSettings
					}
					cidrs = append(cidrs, prefix.Masked().String())
				}
				rule = fields{"conditions": fields{"ip_cidr": cidrs}}
			case cascade.Domain:
				rule = fields{"conditions": fields{"domain_suffix": r.Values}}
			case cascade.Country:
				rule, err = s.geo(r.Values)
				if err != nil {
					return nil, nil, err
				}
			default:
				return nil, nil, errSettings
			}
			if !route(rule, r.Action) {
				return nil, nil, errSettings
			}
			rules = append(rules, rule)
		}
		finish = t.Policy.Default
	}
	last := fields{"conditions": fields{"any_destination": true}}
	if !route(last, finish) {
		return nil, nil, errSettings
	}
	return groups, append(rules, last), nil
}
func route(r fields, action cascade.Action) bool {
	switch action {
	case cascade.Tunnel:
		r["client_chain"] = tunnelGroup
	case cascade.Direct:
		r["action"] = "allow"
	default:
		return false
	}
	return true
}
