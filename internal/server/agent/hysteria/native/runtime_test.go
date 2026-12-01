package native

import (
	"context"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"

	hy2config "laz/internal/common/protocol/hysteria/config"
)

func TestCheckServiceAcceptsRenderedConfigurations(t *testing.T) {
	settings := hy2config.Defaults()
	for _, structured := range []bool{false, true} {
		input := ConfigurationOptions{ListenPort: 443, PublicDomain: "vpn.example.com", MasqueradeURL: "https://example.com", TrafficStatsEnabled: true, TrafficStatsListen: "127.0.0.1:25413", StatsSecret: "private-secret"}
		if structured {
			input.Settings = &settings
		}
		raw, err := RenderConfiguration(input)
		if err != nil {
			t.Fatal(err)
		}
		client := New(Options{Execute: func(_ context.Context, _ *ssh.Client, script string) (string, error) {
			if strings.HasPrefix(script, "sudo cat ") {
				return raw, nil
			}
			return "", nil
		}})
		if err := client.CheckService(context.Background(), nil, "hysteria-server", true, input.TrafficStatsListen); err != nil {
			t.Fatalf("structured=%v: %v", structured, err)
		}
		if err := client.CheckService(context.Background(), nil, "hysteria-server", true, "127.0.0.1:9999"); err == nil {
			t.Fatal("wrong listener accepted")
		}
	}
}
