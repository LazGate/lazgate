package native

import (
	"strings"
	"testing"

	yaml "gopkg.in/yaml.v3"

	hy2config "laz/internal/common/protocol/hysteria/config"
)

func TestRenderConfigurationPreservesInstallModes(t *testing.T) {
	for _, shared := range []bool{false, true} {
		for _, explicit := range []bool{false, true} {
			input := ConfigurationOptions{PublicDomain: "vpn.example.com", ListenPort: 8443, ACMEEmail: "admin@example.com", ObfsEnabled: true, ObfsType: "salamander", ObfsPassword: "obfs-value", MasqueradeURL: "https://example.com", TrafficStatsEnabled: true, TrafficStatsListen: "127.0.0.1:9999", StatsSecret: "stats-value", SharedCaddy: shared}
			settings := hy2config.Defaults()
			settings.Obfs.Type = "salamander"
			settings.Obfs.Password = "configured-value"
			settings.Masquerade.Type = "proxy"
			settings.Masquerade.URL = "https://example.com"
			if explicit {
				input.Settings = &settings
			}
			raw, err := RenderConfiguration(input)
			if err != nil {
				t.Fatal(err)
			}
			var document map[string]any
			if err := yaml.Unmarshal([]byte(raw), &document); err != nil {
				t.Fatal(err)
			}
			stats := document["trafficStats"].(map[string]any)
			acme := document["acme"].(map[string]any)
			if document["listen"] != ":8443" || stats["secret"] != "stats-value" || stats["listen"] != "127.0.0.1:9999" || acme["email"] != "admin@example.com" {
				t.Fatalf("lost install fields: %s", raw)
			}
			if shared && (acme["type"] != "http" || acme["listenHost"] != "127.0.0.1") {
				t.Fatalf("lost Caddy integration: %s", raw)
			}
			wantPassword := "obfs-value"
			if explicit {
				wantPassword = "configured-value"
			}
			if !strings.Contains(raw, wantPassword) || !strings.Contains(raw, "http://127.0.0.1:28262/auth") {
				t.Fatal("lost authentication settings")
			}
			if settings.ListenPort != hy2config.Defaults().ListenPort {
				t.Fatal("render mutated caller settings")
			}
			if !explicit && !shared && !strings.HasPrefix(raw, "listen: :8443\n") {
				t.Fatal("legacy input no longer renders YAML")
			}
		}
	}
}
