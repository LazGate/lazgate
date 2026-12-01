package hysteria

import (
	"strings"
	"testing"

	hy2config "laz/internal/common/protocol/hysteria/config"
)

func TestInstallValidationUsesStructuredMasqueradeSettings(t *testing.T) {
	for _, mode := range []string{"off", "file", "string", "proxy"} {
		t.Run(mode, func(t *testing.T) {
			settings := hy2config.Defaults()
			settings.Masquerade.Type = mode
			settings.Masquerade.Dir = "/opt/masquerade"
			if mode == "proxy" {
				settings.Masquerade.URL = "https://example.com"
			}
			input := InstallInput{
				Settings: &settings, SSHHost: "203.0.113.10", SSHPort: 22,
				NodeName: "Main", HysteriaPort: 443,
				ServerURL: "https://panel.example.com", TrafficStatsListen: "127.0.0.1:25413",
			}
			if err := validateInstallInput(input); err != nil {
				t.Fatalf("valid %s settings rejected: %v", mode, err)
			}
			if mode == "proxy" {
				settings.Masquerade.URL = "example.com"
				if err := validateInstallInput(input); err == nil || !strings.Contains(err.Error(), "HTTP/HTTPS") {
					t.Fatalf("expected actionable proxy URL error, got %v", err)
				}
			}
		})
	}
}

func TestCommandValidationAppliesInstallationDefaults(t *testing.T) {
	settings := hy2config.Defaults()
	command := Hysteria2Command{
		Request: Hysteria2Request{
			Settings: &settings, SSHHost: "203.0.113.10", NodeName: "Main",
			BootstrapPassword: "test-password",
		},
		ServerURL: "https://panel.example.com",
	}
	if err := command.Validate(); err != nil {
		t.Fatalf("form request without internal defaults rejected: %v", err)
	}
	if _, err := InitialInstallState(command); err != nil {
		t.Fatalf("validated request cannot initialize installation: %v", err)
	}
	if command.Request.TrafficStatsListen != "" || command.Request.SSHPort != 0 {
		t.Fatal("validation mutated the original request")
	}
	command.Request.TrafficStatsListen = "0.0.0.0:25413"
	if err := command.Validate(); err == nil {
		t.Fatal("explicit public stats listener must still be rejected")
	}
}
