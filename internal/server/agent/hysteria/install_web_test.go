package hysteria

import (
	"encoding/json"
	"strings"
	"testing"

	hy2config "laz/internal/common/protocol/hysteria/config"
	hy2web "laz/internal/common/managedweb"
	"laz/internal/server/agent/hysteria/native"
)

func TestSharedCaddyPorts(t *testing.T) {
	public := "LISTEN 0 4096 0.0.0.0:80 0.0.0.0:*\nLISTEN 0 4096 [::]:443 [::]:*\n"
	if err := checkHysteriaACMEPort(true, native.ParseTCPListeners(public)); err != nil {
		t.Fatal(err)
	}
	if err := checkHysteriaACMEPort(false, native.ParseTCPListeners(public)); err == nil {
		t.Fatal("standalone ACME accepted occupied port 80")
	}
	m := hy2config.Masquerade{Type: "string", WebMode: "auto"}
	resolved := resolvedHysteriaMasquerade(m, true)
	if resolved.ListenHTTP != hy2web.HTTPAddress || resolved.ListenHTTPS != "" || resolved.ForceHTTPS {
		t.Fatalf("wrong automatic listeners: %+v", resolved)
	}
	if err := checkHysteriaWebPorts(resolved, native.ParseTCPListeners(public)); err != nil {
		t.Fatal(err)
	}
	if err := checkHysteriaACMEPort(true, native.ParseTCPListeners(public+"LISTEN 0 4096 0.0.0.0:28263 0.0.0.0:*\n")); err == nil {
		t.Fatal("occupied internal ACME port accepted")
	}
	if err := checkHysteriaWebPorts(resolved, native.ParseTCPListeners(public+"LISTEN 0 4096 127.0.0.1:28264 0.0.0.0:*\n")); err == nil {
		t.Fatal("occupied internal masquerade port accepted")
	}
	for _, mode := range []string{"manual", "http3"} {
		m.WebMode = mode
		if got := resolvedHysteriaMasquerade(m, true); got.WebMode != mode {
			t.Fatalf("explicit mode %s overridden", mode)
		}
	}
}

func TestSharedCaddyInstallConfig(t *testing.T) {
	c := hy2config.Defaults()
	c.Masquerade.Type = "string"
	for _, settings := range []*hy2config.Config{&c, nil} {
		input := native.ConfigurationOptions{SharedCaddy: true, Settings: settings, ListenPort: 443, PublicDomain: "vpn.example.com", MasqueradeURL: "https://example.com", TrafficStatsListen: "127.0.0.1:9999", TrafficStatsEnabled: true, StatsSecret: "secret"}
		raw, err := native.RenderConfiguration(input)
		if err != nil {
			t.Fatal(err)
		}
		var cfg map[string]any
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			t.Fatal(err)
		}
		acme := cfg["acme"].(map[string]any)
		masq := cfg["masquerade"].(map[string]any)
		if acme["type"] != "http" || acme["listenHost"] != "127.0.0.1" || masq["listenHTTP"] != hy2web.HTTPAddress || masq["listenHTTPS"] != "" {
			t.Fatalf("wrong shared configuration: %s", raw)
		}
	}
	if !strings.Contains(native.AgentUnit(), "-/opt/lazgate/caddy-sites") {
		t.Fatal("agent cannot update its Caddy fragment")
	}
}

func TestCheckMasqueradeTCPPorts(t *testing.T) {
	inventory := "LISTEN 0 4096 0.0.0.0:443 0.0.0.0:*\nLISTEN 0 128 [::]:80 [::]:*\nLISTEN 0 128 127.0.0.1:8080 0.0.0.0:*\n"
	for _, mode := range []string{"auto", "http3"} {
		m := hy2config.Masquerade{Type: "string", WebMode: mode}
		if occupied := checkHysteriaWebPorts(m, native.ParseTCPListeners(inventory)) != nil; occupied != (mode == "auto") {
			t.Fatalf("wrong port decision for %s", mode)
		}
		if err := checkHysteriaWebPorts(m, native.ParseTCPListeners("LISTEN 0 128 0.0.0.0:22 0.0.0.0:*")); err != nil {
			t.Fatal("unrelated TCP port", err)
		}
	}
	m := hy2config.Masquerade{Type: "string", WebMode: "manual", ListenHTTP: "127.0.0.1:8080"}
	if checkHysteriaWebPorts(m, native.ParseTCPListeners(inventory)) == nil {
		t.Fatal("occupied manual listener accepted")
	}
	m.ListenHTTP = "192.0.2.10:8080"
	if err := checkHysteriaWebPorts(m, native.ParseTCPListeners(inventory)); err != nil {
		t.Fatal("different specific address must be allowed", err)
	}
}
