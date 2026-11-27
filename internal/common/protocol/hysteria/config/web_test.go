package hy2config

import (
	"testing"
)

func TestMasqueradeWebModes(t *testing.T) {
	for _, content := range []string{"proxy", "file", "string"} {
		for _, mode := range []string{"auto", "http3", "manual"} {
			t.Run(content+"/"+mode, func(t *testing.T) {
				c := Defaults()
				c.Masquerade.Type = content
				c.Masquerade.WebMode = mode
				c.Masquerade.URL = "https://example.com"
				c.Masquerade.Dir = "/srv/site"
				c.Masquerade.ListenHTTP = "127.0.0.1:8080"
				c.Masquerade.ListenHTTPS = "127.0.0.1:8443"
				runtime, err := c.Runtime(nil, "example.com")
				if err != nil {
					t.Fatal(err)
				}
				masquerade := runtime["masquerade"].(map[string]any)
				if _, exists := masquerade["web_mode"]; exists {
					t.Fatal("LazGate metadata leaked to native configuration")
				}
				httpAddress, httpsAddress, redirect := "127.0.0.1:8080", "127.0.0.1:8443", false
				switch mode {
				case "auto":
					httpAddress, httpsAddress, redirect = ":80", ":443", true
				case "http3":
					httpAddress, httpsAddress = "", ""
				}
				if masquerade["listenHTTP"] != httpAddress || masquerade["listenHTTPS"] != httpsAddress || masquerade["forceHTTPS"] != redirect {
					t.Fatalf("wrong listeners: %+v", masquerade)
				}
				if c.Masquerade.ListenHTTP != "127.0.0.1:8080" {
					t.Fatal("inactive manual values were changed")
				}
			})
		}
	}
}

func TestManualListenerValidation(t *testing.T) {
	c := Defaults()
	c.Masquerade.Type = "string"
	c.Masquerade.WebMode = "manual"
	c.Masquerade.ListenHTTPS = "127.0.0.1:8443"
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	c.Masquerade.ForceHTTPS = true
	if Validate(c) == nil {
		t.Fatal("accepted redirect without HTTP")
	}
	c.Masquerade.ListenHTTP = "127.0.0.1:8080"
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	c.Masquerade.ListenHTTPS = ""
	c.Masquerade.ForceHTTPS = false
	if Validate(c) == nil {
		t.Fatal("accepted HTTP without HTTPS")
	}
	c.Masquerade.ForceHTTPS = true
	c.Masquerade.WebMode = "http3"
	if err := Validate(c); err != nil {
		t.Fatal("inactive manual redirect must not affect HTTP/3", err)
	}
	c.Masquerade.WebMode = "unknown"
	if Validate(c) == nil {
		t.Fatal("accepted unknown web mode")
	}
	c.Masquerade.Type = "off"
	c.Masquerade.WebMode = "auto"
	runtime, err := c.Runtime(nil, "example.com")
	if err != nil || runtime["masquerade"] != nil {
		t.Fatal("disabled masquerade has listeners", runtime, err)
	}
}
