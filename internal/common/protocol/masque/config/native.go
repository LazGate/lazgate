package config

import (
	"errors"
	"laz/internal/common/domainname"
	"net"
	"net/netip"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"laz/internal/common/protocol/netpolicy"
)

// Integration is owned by the installer, never accepted from the settings API.
type Integration struct {
	Domain            string
	BindIPv6          bool
	OutgoingIPv6      bool
	AuthorizationURL  string
	AccountingAddress string
	HealthAddress     string
	CertificatePath   string
	PrivateKeyPath    string
	ClientCAPath      string
}

type nativeListener struct {
	Address   string    `toml:"listen_addr"`
	Transport Transport `toml:"transport"`
	Shards    int       `toml:"shards"`
	Auth      struct {
		Enabled bool     `toml:"enabled"`
		Mode    AuthMode `toml:"mode"`
	} `toml:"auth"`
}

type targetPolicy struct {
	Allow []string `toml:"allow_targets"`
	Deny  []string `toml:"deny_targets"`
}

type nativeProxy struct {
	Proxy
	targetPolicy
}

type nativeIP struct {
	Enabled    bool   `toml:"enabled"`
	RequireTUN bool   `toml:"require_tun"`
	Name       string `toml:"tun_name"`
	MTU        int    `toml:"tun_mtu"`
	Offload    bool   `toml:"tun_offload"`
	IPv4Pool   string `toml:"ipv4_pool"`
	IPv6Pool   string `toml:"ipv6_pool"`
	targetPolicy
}

type nativeConfig struct {
	Authorization struct {
		Backend string `toml:"backend"`
		HTTP    struct {
			URL          string `toml:"url"`
			CacheTTL     int    `toml:"cache_ttl_secs"`
			ClientCAPath string `toml:"client_ca_path,omitempty"`
		} `toml:"http"`
	} `toml:"authorization"`
	Accounting struct {
		Address string `toml:"listen_addr"`
	} `toml:"accounting"`
	Observability struct {
		Address string `toml:"listen_addr"`
	} `toml:"observability"`
	TLS struct {
		CertificatePath string `toml:"cert_path"`
		PrivateKeyPath  string `toml:"key_path"`
	} `toml:"tls"`
	Listeners []nativeListener `toml:"listeners"`
	Server    Limits           `toml:"server"`
	QUIC      struct {
		QUIC
		EnableDatagram bool `toml:"enable_dgram"`
	} `toml:"quic"`
	HTTP2    HTTP2Settings `toml:"http2"`
	TCP      nativeProxy   `toml:"tcp_proxy"`
	UDP      nativeProxy   `toml:"udp_proxy"`
	IP       nativeIP      `toml:"ip_proxy"`
	Outbound struct {
		DefaultRoute string `toml:"default_route"`
	} `toml:"outbound"`
}

func loopback(address string) bool {
	a, err := netip.ParseAddrPort(address)
	return err == nil && a.Addr().IsLoopback() && a.Addr().Zone() == "" && a.Port() != 0
}

func managedPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && !strings.ContainsAny(path, "\x00\r\n")
}

func Render(c Config, integration Integration) ([]byte, error) {
	if err := Validate(c); err != nil {
		return nil, err
	}
	canonicalDomain, domainErr := domainname.Domain(integration.Domain)
	if domainErr != nil {
		return nil, domainErr
	}
	integration.Domain = canonicalDomain
	if err := ValidateEndpoint(integration.Domain); err != nil {
		return nil, err
	}
	u, err := url.Parse(integration.AuthorizationURL)
	if err != nil || u.Scheme != "http" || !loopback(u.Host) || u.User != nil || u.Path != "/authorize" || u.RawQuery != "" || u.Fragment != "" || u.ForceQuery {
		return nil, errors.New("MASQUE authorization must use the local authorize endpoint")
	}
	if !loopback(integration.AccountingAddress) || !loopback(integration.HealthAddress) {
		return nil, errors.New("MASQUE accounting and health endpoints must be loopback addresses")
	}
	if !managedPath(integration.CertificatePath) || !managedPath(integration.PrivateKeyPath) {
		return nil, errors.New("MASQUE TLS paths must be absolute")
	}
	if c.AuthMode == ClientCertificate && !managedPath(integration.ClientCAPath) {
		return nil, errors.New("MASQUE client certificate authentication requires a client CA")
	}
	var n nativeConfig
	n.Authorization.Backend = "http"
	n.Authorization.HTTP.URL = integration.AuthorizationURL
	if c.AuthMode == ClientCertificate {
		n.Authorization.HTTP.ClientCAPath = integration.ClientCAPath
	}
	n.Accounting.Address, n.Observability.Address = integration.AccountingAddress, integration.HealthAddress
	n.TLS.CertificatePath, n.TLS.PrivateKeyPath = integration.CertificatePath, integration.PrivateKeyPath
	bind := "0.0.0.0"
	if integration.BindIPv6 {
		bind = "::"
	}
	for _, l := range c.Listeners {
		v := nativeListener{Address: net.JoinHostPort(bind, strconv.Itoa(l.Port)), Transport: l.Transport, Shards: 1}
		v.Auth.Enabled, v.Auth.Mode = true, c.AuthMode
		n.Listeners = append(n.Listeners, v)
	}
	n.Server, n.QUIC.QUIC, n.HTTP2 = c.Limits, c.QUIC, c.HTTP2
	n.QUIC.EnableDatagram = c.UDP.Enabled || c.IP.Enabled
	policy := targetPolicy{Allow: []string{"0.0.0.0/0", "::/0"}, Deny: []string{}}
	if c.ProtectInternal {
		policy.Deny = netpolicy.InternalNetworks()
	}
	if !integration.OutgoingIPv6 {
		policy.Allow = []string{"0.0.0.0/0"}
		policy.Deny = append(policy.Deny, "::/0")
	}
	n.TCP, n.UDP = nativeProxy{c.TCP, policy}, nativeProxy{c.UDP, policy}
	// MASQUE expects both pools even for IPv4-only egress; the destination ACL
	// blocks IPv6 independently of the transport used to reach the listener.
	n.IP = nativeIP{c.IP.Enabled, c.IP.Enabled, "masque0", c.IP.MTU, c.IP.Offload, c.IP.IPv4Pool, c.IP.IPv6Pool, policy}
	n.Outbound.DefaultRoute = "direct"
	return toml.Marshal(n)
}
