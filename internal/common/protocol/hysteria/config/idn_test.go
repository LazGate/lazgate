package hy2config

import (
	"testing"
)

func TestNormalizeAddressNamesPreservesCredentialsAndInput(t *testing.T) {
	c := Defaults()
	c.Resolver = Resolver{Type: "tls", Addr: "пример.рф:853", SNI: "пример.рф", Timeout: "10s"}
	c.Masquerade.Type = "proxy"
	c.Masquerade.URL = "https://user:fixture@пример.рф/path?q=1"
	c.Outbounds = []Outbound{{Name: "proxy", Type: "socks5", Addr: "пример.рф:1080", Username: "user", Password: "fixture"}}
	n, err := c.NormalizeNames()
	if err != nil {
		t.Fatal(err)
	}
	if n.Resolver.Addr != "xn--e1afmkfd.xn--p1ai:853" || n.Resolver.SNI != "xn--e1afmkfd.xn--p1ai" || n.Outbounds[0].Addr != "xn--e1afmkfd.xn--p1ai:1080" || n.Outbounds[0].Password != "fixture" || n.Masquerade.URL != "https://user:fixture@xn--e1afmkfd.xn--p1ai/path?q=1" {
		t.Fatal("wrong normalized address or credentials")
	}
	if c.Outbounds[0].Addr != "пример.рф:1080" {
		t.Fatal("mutated caller")
	}
	rendered, err := c.Runtime(map[string]any{"acme": map[string]any{}}, "Пример.РФ.")
	if err != nil {
		t.Fatal(err)
	}
	if rendered["acme"].(map[string]any)["domains"].([]string)[0] != "xn--e1afmkfd.xn--p1ai" {
		t.Fatal("ACME domain not canonical")
	}
}
