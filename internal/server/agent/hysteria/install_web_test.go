package hysteria

import (
	"encoding/json"
	"strings"
	"testing"

	hy2web "laz/internal/common/managedweb"
	hy2config "laz/internal/common/protocol/hysteria/config"
	"laz/internal/server/agent/hysteria/native"
)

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
