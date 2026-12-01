package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestDefaultsAndRoundTrip(t *testing.T) {
	c := Defaults()
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Decode(raw); err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{"unknown":true}`, `{} {}`, `null`} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestValidation(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Config)
	}{
		{"no listeners", func(c *Config) { c.Listeners = nil }},
		{"duplicate", func(c *Config) { c.Listeners = append(c.Listeners, c.Listeners[0]) }},
		{"port", func(c *Config) { c.Listeners[0].Port = 65536 }},
		{"transport", func(c *Config) { c.Listeners[0].Transport = "udp" }},
		{"auth", func(c *Config) { c.AuthMode = "off" }},
		{"proxy", func(c *Config) { c.TCP.Enabled = false; c.UDP.Enabled = false; c.IP.Enabled = false }},
		{"pool", func(c *Config) { c.IP.IPv4Pool = "10.89.0.1/16" }},
		{"public pool", func(c *Config) { c.IP.IPv4Pool = "8.8.8.0/24" }},
		{"window", func(c *Config) { c.QUIC.InitialMaxData = c.QUIC.MaxConnectionWindow + 1 }},
		{"mtu", func(c *Config) { c.IP.MTU = 1500 }},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := Defaults()
			c.ProtectInternal = true
			test.change(&c)
			if Validate(c) == nil {
				t.Fatal("accepted invalid configuration")
			}
		})
	}
	c := Defaults()
	c.Listeners = append(c.Listeners, Listener{HTTP2, 443})
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	for _, domain := range []string{"127.0.0.1", "::1", "[::1]", "localhost", "999.999.999.999", "vpn.example.com:443", "https://vpn.example.com", "vpn\n.example.com"} {
		if ValidateEndpoint(domain) == nil {
			t.Errorf("accepted %q", domain)
		}
	}
	if err := ValidateEndpoint("vpn.example.com"); err != nil {
		t.Fatal(err)
	}
}

func integration() Integration {
	return Integration{Domain: "vpn.example.com", AuthorizationURL: "http://127.0.0.1:28263/authorize", AccountingAddress: "127.0.0.1:9091", HealthAddress: "127.0.0.1:9090", CertificatePath: "/etc/masque/certs/server.crt", PrivateKeyPath: "/etc/masque/certs/server.key", ClientCAPath: "/etc/masque/certs/client-ca.pem"}
}

func TestNativeRendering(t *testing.T) {
	for _, mode := range []AuthMode{Basic, ClientCertificate} {
		for _, ipv6 := range []bool{false, true} {
			c := Defaults()
			c.AuthMode = mode
			c.Listeners = append(c.Listeners, Listener{HTTP2, 443})
			i := integration()
			i.OutgoingIPv6 = ipv6
			i.BindIPv6 = true
			raw, err := Render(c, i)
			if err != nil {
				t.Fatal(err)
			}
			var decoded nativeConfig
			if err = toml.Unmarshal(raw, &decoded); err != nil {
				t.Fatal(err)
			}
			if len(decoded.Listeners) != 2 || !decoded.IP.RequireTUN || decoded.Authorization.HTTP.CacheTTL != 0 {
				t.Fatal(string(raw))
			}
			if decoded.QUIC.InitialMaxData != c.QUIC.InitialMaxData || decoded.TCP.ConnectTimeoutSeconds != 10 {
				t.Fatal("embedded TOML fields were lost")
			}
			for _, l := range decoded.Listeners {
				if l.Auth.Mode != mode || !l.Auth.Enabled || l.Address != "[::]:443" {
					t.Fatal("inconsistent listeners")
				}
			}
			if (decoded.Authorization.HTTP.ClientCAPath != "") != (mode == ClientCertificate) {
				t.Fatal("wrong client CA")
			}
			for _, p := range []targetPolicy{decoded.TCP.targetPolicy, decoded.UDP.targetPolicy, decoded.IP.targetPolicy} {
				denied := "," + strings.Join(p.Deny, ",") + ","
				if strings.Contains(denied, ",::ffff:0:0/96,") || !strings.Contains(denied, ",127.0.0.0/8,") || !strings.Contains(denied, ",10.0.0.0/8,") {
					t.Fatal("internal policy must block private targets without blocking all mapped IPv4")
				}
				if strings.Contains(strings.Join(p.Deny, ","), "::/0") == ipv6 {
					t.Fatal("incorrect egress policy")
				}
			}
			if strings.Contains(string(raw), "ech") || strings.Contains(string(raw), "socks5") {
				t.Fatal("unexpected feature")
			}
		}
	}
}

func TestRejectUnsafeIntegration(t *testing.T) {
	for _, mutate := range []func(*Integration){
		func(i *Integration) { i.Domain = "1.2.3.4" },
		func(i *Integration) { i.AuthorizationURL = "http://example.com/authorize" },
		func(i *Integration) { i.AccountingAddress = "0.0.0.0:9091" },
		func(i *Integration) { i.HealthAddress = "[::]:9090" },
		func(i *Integration) { i.CertificatePath = "relative.crt" },
		func(i *Integration) { i.ClientCAPath = "" },
	} {
		i := integration()
		mutate(&i)
		c := Defaults()
		c.AuthMode = ClientCertificate
		if _, err := Render(c, i); err == nil {
			t.Fatal("accepted unsafe integration")
		}
	}
}
