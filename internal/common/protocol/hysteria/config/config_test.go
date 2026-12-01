package hy2config

import (
	"encoding/json"
	"net"
	"strings"
	"testing"
)

func TestDefaultsAndRuntimePreserveIntegration(t *testing.T) {
	c := Defaults()
	if len(c.Outbounds) != 0 {
		t.Fatal("default settings must not create outbounds")
	}
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	base := map[string]any{"auth": map[string]any{"type": "http", "http": map[string]any{"url": "http://127.0.0.1/auth"}}, "trafficStats": map[string]any{"secret": "private"}, "acme": map[string]any{"email": "owner@example.com", "domains": []string{"old.example"}}, "ech": map[string]any{"keyPath": "/keys/ech"}}
	c.BlockedCountries = []string{"FI", "RU"}
	c.Obfs.Type = "gecko"
	c.Obfs.Password = "secret"
	c.Masquerade.Type = "string"
	c.Masquerade.Content = "hello"
	rendered, err := c.Runtime(base, "new.example")
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(rendered)
	s := string(raw)
	for _, value := range []string{"private", "owner@example.com", "/keys/ech", "new.example", "reject(127.0.0.0/8)", "reject(169.254.0.0/16)", "reject(geoip:fi)", "reject(geoip:ru)", `"maxIdleTimeout":"30s"`, `"maxIncomingStreams":1024`, `"disableUDP":false`} {
		if !strings.Contains(s, value) {
			t.Fatalf("missing %s: %s", value, s)
		}
	}
}
func TestInvalidSettings(t *testing.T) {
	for name, mutate := range map[string]func(*Config){"port": func(c *Config) { c.ListenPort = 0 }, "window": func(c *Config) { c.QUIC.MaxStreamReceiveWindow = 1 }, "timeout": func(c *Config) { c.QUIC.MaxIdleTimeout = "1s" }, "country": func(c *Config) { c.BlockedCountries = []string{"XX"} }, "gecko": func(c *Config) { c.Obfs.Type = "gecko"; c.Obfs.Password = "secret"; c.Obfs.MaxPacketSize = 2 }, "proxy": func(c *Config) { c.Masquerade.Type = "proxy"; c.Masquerade.URL = "file:///etc/passwd" }, "dns": func(c *Config) { c.Resolver.Type = "tls"; c.Resolver.Addr = "1.1.1.1" }, "bandwidth": func(c *Config) { c.Bandwidth.Up = "-20 mbps" }, "ports": func(c *Config) { c.Sniff.TCPPorts = "443-80" }, "duplicate exits": func(c *Config) {
		c.Outbounds = []Outbound{{Name: "direct", Type: "direct", Mode: "auto"}, {Name: "direct", Type: "direct", Mode: "auto"}}
	}} {
		t.Run(name, func(t *testing.T) {
			c := Defaults()
			mutate(&c)
			if Validate(c) == nil {
				t.Fatal("accepted invalid settings")
			}
		})
	}
}

func TestInternalACLAllowsPublicIPv4(t *testing.T) {
	rendered, err := Defaults().Runtime(nil, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	rules, err := OrdinaryACL(rendered["acl"].(map[string]any))
	if err != nil {
		t.Fatal(err)
	}
	for _, addr := range []string{"1.1.1.1", "8.8.8.8", "104.16.249.249", "2606:4700:4700::1111", "10.0.0.1", "127.0.0.1", "169.254.169.254", "::ffff:10.0.0.1", "::1", "fc00::1", "fe80::1"} {
		t.Run(addr, func(t *testing.T) {
			blocked := false
			for _, rule := range rules {
				cidr := strings.TrimSuffix(strings.TrimPrefix(rule, "reject("), ")")
				_, network, err := net.ParseCIDR(cidr)
				if err == nil && network.Contains(net.ParseIP(addr)) {
					blocked = true
				}
			}
			wantBlocked := addr != "1.1.1.1" && addr != "8.8.8.8" && addr != "104.16.249.249" && addr != "2606:4700:4700::1111"
			if blocked != wantBlocked {
				t.Fatalf("blocked = %v, want %v", blocked, wantBlocked)
			}
		})
	}
}

func TestRuntimeRejectsUnmanagedNativeACLBeforeMutation(t *testing.T) {
	for _, acl := range []map[string]any{
		{"rules": []any{map[string]any{"outbound": "direct"}}},
		{"rulesFile": "/etc/hysteria/custom-rules.yaml"},
	} {
		current := map[string]any{"acl": acl, "listen": ":8443"}
		before, _ := json.Marshal(current)
		if _, err := Defaults().Runtime(current, "example.com"); err == nil {
			t.Fatal("accepted unmanaged native ACL")
		}
		after, _ := json.Marshal(current)
		if string(before) != string(after) {
			t.Fatal("rejected configuration was mutated")
		}
	}
	current := map[string]any{"acl": map[string]any{"rules": []any{}, "rulesFile": ""}}
	rendered, err := Defaults().Runtime(current, "example.com")
	if err != nil {
		t.Fatal(err)
	}
	acl := rendered["acl"].(map[string]any)
	if _, ok := acl["inline"]; ok {
		t.Fatal("retained inline rules")
	}
	if _, ok := acl["rulesFile"]; ok {
		t.Fatal("retained empty native rulesFile")
	}
}
