// Package config defines the shared Shoes settings for the panel and agent.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/netip"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"golang.org/x/net/http/httpguts"
	"gopkg.in/yaml.v3"
)

const (
	Certificate = "public"
	Production  = "https://acme-v02.api.letsencrypt.org/directory"
	Staging     = "https://acme-staging-v02.api.letsencrypt.org/directory"
)

type Settings struct {
	LogLevel         string `json:"log_level,omitempty"`
	BindIPv4Only     bool   `json:"bind_ipv4_only,omitempty"`
	geoFile          string
	IPv4Only         bool           `json:"-"`
	DNS              []Upstream     `json:"dns,omitempty"`
	BlockedCountries []string       `json:"blocked_countries,omitempty"`
	ACLYAML          string         `json:"acl_yaml,omitempty"`
	OutboundYAML     string         `json:"outbound_yaml,omitempty"`
	Client           map[string]int `json:"client,omitempty"`
	Tunnel           *Tunnel        `json:"-"`

	Port       uint16         `json:"port"`
	Workers    int            `json:"workers"`
	Endpoints  int            `json:"endpoints"`
	UDP        bool           `json:"udp_enabled"`
	Idle       int            `json:"udp_idle_seconds"`
	SpeedTest  bool           `json:"speed_test"`
	Sniff      bool           `json:"sniff"`
	Salamander string         `json:"salamander,omitempty"`
	Algorithm  string         `json:"algorithm"`
	Policy     string         `json:"stream_policy"`
	Discovery  bool           `json:"path_mtu_discovery"`
	Ceiling    int            `json:"max_udp_payload"`
	TX         int            `json:"datagram_tx_queue"`
	RX         int            `json:"datagram_rx_queue"`
	Global     map[string]int `json:"global,omitempty"`
	Windows    map[string]int `json:"windows,omitempty"`
	Web        *Web           `json:"masquerade,omitempty"`
	Staging    bool           `json:"staging,omitempty"`
	LocalHTTP  string         `json:"local_http,omitempty"`
}
type Web struct {
	Mode     string            `json:"mode" yaml:"mode"`
	Content  string            `json:"content" yaml:"content"`
	HTML     bool              `json:"html" yaml:"html"`
	Status   int               `json:"status" yaml:"status"`
	Headers  map[string]string `json:"headers,omitempty" yaml:"headers,omitempty"`
	HTTP     string            `json:"listen_http,omitempty" yaml:"listen_http,omitempty"`
	HTTPS    string            `json:"listen_https,omitempty" yaml:"listen_https,omitempty"`
	Redirect bool              `json:"force_https,omitempty" yaml:"force_https,omitempty"`
}
type Integration struct {
	AuthSocket, ManagementSocket string
}

func Defaults() Settings {
	return Settings{LogLevel: "error", Port: 443, UDP: true, Idle: 60, SpeedTest: true, Algorithm: "abcgh", Policy: "adaptive", Discovery: true, Ceiling: 1452, TX: 1 << 20, RX: 256 << 10}
}

var errSettings = errors.New("invalid Shoes settings")

func Decode(b []byte) (Settings, error) {
	s := Defaults()
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if len(bytes.TrimSpace(b)) == 0 || bytes.TrimSpace(b)[0] != '{' || dec.Decode(&s) != nil || dec.Decode(new(any)) != io.EOF {
		return Settings{}, errSettings
	}
	return s, s.Validate()
}
func (s Settings) Validate() error {
	for _, d := range s.DNS {
		if !d.valid() {
			return errSettings
		}
	}
	if _, _, e := s.routing(); e != nil {
		return e
	}

	switch s.LogLevel {
	case "", "off", "error", "warn", "info", "debug", "trace":
	default:
		return errSettings
	}
	if s.Port == 0 || s.Workers < 0 || s.Workers > 32768 || s.Endpoints < 0 || s.Endpoints > 32768 || s.Idle < 2 || s.Idle > 600 {
		return errSettings
	}
	if s.Algorithm != "abcgh" && s.Algorithm != "bbr" && s.Algorithm != "cubic" || s.Policy != "adaptive" && s.Policy != "standard" && s.Policy != "grants" {
		return errSettings
	}
	overhead := 0
	if s.Salamander != "" {
		if len(s.Salamander) < 4 {
			return errSettings
		}
		overhead = 8
	}
	if s.Ceiling < 1200+overhead || s.Ceiling > 1472 {
		return errSettings
	}
	minimum := 1200
	if s.Discovery {
		minimum = s.Ceiling - overhead
	}
	if s.TX < minimum || s.RX < minimum || s.TX > 64<<20 || s.RX > 64<<20 {
		return errSettings
	}
	for layer, opts := range []map[string]int{s.Global, s.Windows, s.Client} {
		for key, value := range opts {
			if value <= 0 {
				return errSettings
			}
			switch key {
			case "datagram_rx_queue", "datagram_tx_queue":
				if layer != 2 || value < 1452 || value > 64<<20 {
					return errSettings
				}
			case "quic_send_window", "quic_receive_window":
				if value < 65536 || value > 64<<20 {
					return errSettings
				}
			case "quic_stream_window":
				if value < 16384 || value > 64<<20 {
					return errSettings
				}
			default:
				if layer != 0 {
					return errSettings
				}
				switch key {
				case "max_connections", "max_connections_per_ip", "max_streams", "max_udp_destinations", "quic_memory_bytes":
				case "max_streams_per_connection":
					if value > 65535 {
						return errSettings
					}
				case "hy2_quic_idle_seconds":
					if value > 4294967295 {
						return errSettings
					}
				case "hy2_fragment_ttl_ms":
					if value > 60000 {
						return errSettings
					}
				case "quic_socket_buffer":
					if value < 65536 || value > 16<<20 {
						return errSettings
					}
				case "quic_dns_memory_bytes":
					if value < 1<<20 || value > 1<<30 {
						return errSettings
					}
				default:
					return errSettings
				}
			}
		}
	}
	if s.LocalHTTP != "" {
		a, err := netip.ParseAddrPort(s.LocalHTTP)
		if err != nil || !a.Addr().IsLoopback() || a.Port() == 0 {
			return errSettings
		}
	}
	if w := s.Web; w != nil {
		if w.Status < 200 || w.Status > 599 || w.Status == 233 || (w.Status == 204 || w.Status == 205 || w.Status == 304) && w.Content != "" {
			return errSettings
		}
		seen := map[string]bool{}
		for name, v := range w.Headers {
			k := strings.ToLower(name)
			if seen[k] || !httpguts.ValidHeaderFieldName(k) || !httpguts.ValidHeaderFieldValue(v) || strings.HasPrefix(k, "hysteria-") {
				return errSettings
			}
			seen[k] = true
			switch k {
			case "connection", "transfer-encoding", "content-length", "keep-alive", "upgrade", "proxy-connection", "te", "trailer", "content-encoding", "alt-svc":
				return errSettings
			}
		}
		switch w.Mode {
		case "manual":
			if w.HTTP == w.HTTPS || w.Redirect && (w.HTTP == "" || w.HTTPS == "") {
				return errSettings
			}
			http, https := netip.AddrPort{}, netip.AddrPort{}
			for _, listener := range []struct {
				raw    string
				target *netip.AddrPort
			}{{w.HTTP, &http}, {w.HTTPS, &https}} {
				if listener.raw == "" {
					continue
				}
				a, e := netip.ParseAddrPort(listener.raw)
				if e != nil || a.Port() == 0 || a.Addr().Zone() != "" || a.Addr().Is4In6() {
					return errSettings
				}
				*listener.target = a
			}
			local, _ := netip.ParseAddrPort(s.LocalHTTP)
			if overlaps(http, https) || overlaps(http, local) || overlaps(https, local) || https.Port() == 80 {
				return errSettings
			}
			if http.Port() == 80 && (local.IsValid() || http.Addr().IsLoopback()) {
				return errSettings
			}
		case "auto", "http3":
			if w.HTTP != "" || w.HTTPS != "" || w.Redirect {
				return errSettings
			}
		default:
			return errSettings
		}
	}
	return nil
}

// Linux dual-stack wildcards also occupy IPv4 on the managed hosts.
func overlaps(a, b netip.AddrPort) bool {
	if !a.IsValid() || !b.IsValid() || a.Port() != b.Port() {
		return false
	}
	x, y := a.Addr(), b.Addr()
	return x == y || x.IsUnspecified() && (x.Is6() || y.Is4()) || y.IsUnspecified() && (y.Is6() || x.Is4())
}

var label = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func validDomain(s string) bool {
	if len(s) > 253 || !strings.Contains(s, ".") || net.ParseIP(s) != nil {
		return false
	}
	for _, v := range strings.Split(s, ".") {
		if !label.MatchString(v) {
			return false
		}
	}
	return true
}
func parallelism(n int) any {
	if n == 0 {
		return "auto"
	}
	return n
}

type fields = map[string]any

func (s Settings) Render(domain string, i Integration) ([]byte, error) {
	domain = strings.ToLower(domain)
	if !validDomain(domain) || !filepath.IsAbs(i.AuthSocket) || !filepath.IsAbs(i.ManagementSocket) || i.AuthSocket == i.ManagementSocket {
		return nil, errSettings
	}
	if err := s.Validate(); err != nil {
		return nil, err
	}
	g := fields{"workers": parallelism(s.Workers), "auth": fields{"socket": i.AuthSocket, "timeout": "2s"}, "management": fields{"socket": i.ManagementSocket}, "quic_socket_buffer": 8 << 20, "hy2_fragment_ttl_ms": 500}
	if s.LogLevel != "" {
		g["log_level"] = s.LogLevel
	}
	for k, v := range s.Global {
		g[k] = v
	}
	ca, dir := Production, "production"
	if s.Staging {
		ca, dir = Staging, "staging"
	}
	// Share the HTTP-01 socket with the automatic website. On Linux the
	// dual-stack wildcard also accepts IPv4; preserve explicit manual binds.
	listen := "[::]:80"
	if s.BindIPv4Only {
		listen = "0.0.0.0:80"
	}
	if s.Web != nil && s.Web.Mode == "manual" {
		if http, e := netip.ParseAddrPort(s.Web.HTTP); e == nil && http.Port() == 80 {
			listen = s.Web.HTTP
		}
	}
	if s.LocalHTTP != "" {
		listen = s.LocalHTTP
	}
	cert := fields{"certificate_source": Certificate, "type": "acme", "domains": []string{domain}, "directory_url": ca, "terms_of_service": true, "state_dir": filepath.Join("/var/lib/shoes/acme", dir, domain), "challenge": fields{"type": "http01", "listen": []string{listen}}}
	p := fields{"type": "hysteria2", "auth": "external", "udp_enabled": s.UDP, "udp_idle_timeout": strconv.Itoa(s.Idle) + "s", "speed_test": s.SpeedTest,
		"congestion": fields{"algorithm": s.Algorithm, "stream_policy": s.Policy}, "path_mtu_discovery": s.Discovery, "max_udp_payload": s.Ceiling, "datagram_tx_queue": s.TX, "datagram_rx_queue": s.RX}
	for k, v := range s.Windows {
		p[k] = v
	}
	if s.Salamander != "" {
		p["obfs"] = fields{"type": "salamander", "password": s.Salamander}
	}
	if s.Web != nil {
		web := *s.Web
		if web.Mode == "auto" && s.LocalHTTP != "" {
			web.Mode = "manual"
			web.HTTP = s.LocalHTTP
		} else if web.Mode == "auto" && !s.BindIPv4Only {
			web.Mode = "manual"
			web.HTTP, web.HTTPS, web.Redirect = listen, "[::]:443", true
		}
		p["masquerade"] = web
	}
	// Omitting default_dns retains Shoes' native 60-second cache. Explicit
	// system DNS has no cache by default and ignores Hickory's IP strategy.
	// The IPv6 CIDR guard remains in routing() for every resolver.
	if len(s.DNS) > 0 {
		dns := append([]Upstream(nil), s.DNS...)
		if s.IPv4Only {
			for k := range dns {
				if dns[k].URL != "system" {
					dns[k].Strategy = "ipv4_only"
				}
			}
		}
		g["default_dns"] = fields{"servers": dns}
	}
	groups, rules, err := s.routing()
	if err != nil {
		return nil, err
	}
	bind := "::"
	if s.BindIPv4Only {
		bind = "0.0.0.0"
	}
	server := fields{"address": net.JoinHostPort(bind, strconv.Itoa(int(s.Port))), "transport": "quic", "quic_settings": fields{"certificate_source": Certificate, "alpn_protocols": []string{"h3"}, "num_endpoints": parallelism(s.Endpoints)}, "protocol": p, "rules": rules, "sniff": s.Sniff}
	entries := append([]fields{{"global_settings": g}, cert}, groups...)
	return yaml.Marshal(append(entries, server))
}
