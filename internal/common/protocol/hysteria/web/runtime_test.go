package hy2web

import (
	hy2config "laz/internal/common/protocol/hysteria/config"
	"testing"
)

func TestRuntime(t *testing.T) {
	for _, managed := range []bool{false, true} {
		for _, mode := range []string{"auto", "http3", "manual"} {
			c := hy2config.Defaults()
			c.Masquerade.Type, c.Masquerade.WebMode = "string", mode
			c.Masquerade.ListenHTTP = "127.0.0.1:8888"
			c.Masquerade.ListenHTTPS = "127.0.0.1:8443"
			current := map[string]any{"acme": map[string]any{"email": "owner@example.com"}, "auth": "untouched"}
			runtime, err := Runtime(c, current, "hy.example.com", managed)
			if err != nil {
				t.Fatal(err)
			}
			if c.Masquerade.WebMode != mode || runtime["auth"] != "untouched" {
				t.Fatal("stored settings or integration changed")
			}
			acme := runtime["acme"].(map[string]any)
			if acme["email"] != "owner@example.com" {
				t.Fatal("lost ACME email")
			}
			if managed && (acme["type"] != "http" || acme["listenHost"] != "127.0.0.1" || acme["http"].(map[string]any)["altPort"] != 28263) {
				t.Fatal(acme)
			}
			m := runtime["masquerade"].(map[string]any)
			http, https, force := c.Masquerade.WebListeners()
			if managed && mode == "auto" {
				http, https, force = "127.0.0.1:28264", "", false
			}
			if m["listenHTTP"] != http || m["listenHTTPS"] != https || m["forceHTTPS"] != force {
				t.Fatal(m)
			}
		}
	}
	c := hy2config.Defaults()
	c.Masquerade.Type = "off"
	runtime, err := Runtime(c, map[string]any{"tls": "preserved"}, "hy.example.com", true)
	if err != nil || runtime["masquerade"] != nil || runtime["acme"] != nil || runtime["tls"] != "preserved" {
		t.Fatal(runtime, err)
	}
}
