package native

import (
	"encoding/json"
	"fmt"
	"strings"

	yaml "gopkg.in/yaml.v3"

	hy2config "laz/internal/common/protocol/hysteria/config"
	hy2web "laz/internal/common/protocol/hysteria/web"
)

func decodeSettings(raw string) (hy2config.Config, error) {
	var err error
	var current map[string]any
	if err = yaml.Unmarshal([]byte(raw), &current); err != nil {
		return hy2config.Config{}, err
	}
	settings, err := settingsFromRuntime(current)
	if err != nil {
		return settings, err
	}

	return settings, nil
}

// ConfigurationOptions contains only the inputs needed to render a native document.
type ConfigurationOptions struct {
	ManagedCertificate              bool
	Settings                        *hy2config.Config
	PublicDomain                    string
	ListenPort                      int
	ACMEEmail                       string
	ObfsEnabled                     bool
	ObfsType, ObfsPassword          string
	MasqueradeURL                   string
	TrafficStatsEnabled             bool
	TrafficStatsListen, StatsSecret string
	SharedCaddy                     bool
}

func RenderConfiguration(input ConfigurationOptions) (string, error) {
	raw, err := renderConfiguration(input)
	if err != nil || !input.ManagedCertificate {
		return raw, err
	}
	var document map[string]any
	if err = yaml.Unmarshal([]byte(raw), &document); err != nil {
		return "", err
	}
	delete(document, "acme")
	document["tls"] = map[string]any{"cert": "/etc/hysteria/certs/server.crt", "key": "/etc/hysteria/certs/server.key"}
	encoded, err := json.Marshal(document)
	return string(encoded), err
}
func renderConfiguration(input ConfigurationOptions) (string, error) {
	if input.Settings != nil {
		settings := *input.Settings
		settings.ListenPort = input.ListenPort
		base := map[string]any{"acme": map[string]any{"domains": []string{input.PublicDomain}}, "auth": map[string]any{"type": "http", "http": map[string]any{"url": "http://127.0.0.1:28262/auth"}}, "trafficStats": map[string]any{"listen": input.TrafficStatsListen, "secret": input.StatsSecret}}
		if input.ACMEEmail != "" {
			base["acme"].(map[string]any)["email"] = input.ACMEEmail
		}
		result, err := hy2web.Runtime(settings, base, input.PublicDomain, input.SharedCaddy)
		if err != nil {
			return "", err
		}
		raw, err := json.Marshal(result)
		if err != nil {
			return "", err
		}
		return string(raw), nil
	}
	var b strings.Builder
	fmt.Fprintf(&b, "listen: :%d\n", input.ListenPort)
	b.WriteString("acme:\n")
	b.WriteString("  domains:\n")
	fmt.Fprintf(&b, "    - %s\n", input.PublicDomain)
	if input.ACMEEmail != "" {
		fmt.Fprintf(&b, "  email: %s\n", input.ACMEEmail)
	}
	b.WriteString("auth:\n")
	b.WriteString("  type: http\n")
	b.WriteString("  http:\n")
	b.WriteString("    url: http://127.0.0.1:28262/auth\n")
	if input.ObfsEnabled {
		b.WriteString("obfs:\n")
		fmt.Fprintf(&b, "  type: %s\n", input.ObfsType)
		if input.ObfsType == "salamander" {
			b.WriteString("  salamander:\n")
			fmt.Fprintf(&b, "    password: %q\n", input.ObfsPassword)
		}
	}
	b.WriteString("masquerade:\n")
	b.WriteString("  type: proxy\n")
	b.WriteString("  proxy:\n")
	fmt.Fprintf(&b, "    url: %s\n", input.MasqueradeURL)
	b.WriteString("    rewriteHost: true\n")
	if input.TrafficStatsEnabled {
		b.WriteString("trafficStats:\n")
		fmt.Fprintf(&b, "  listen: %s\n", input.TrafficStatsListen)
		fmt.Fprintf(&b, "  secret: %q\n", input.StatsSecret)
	}
	if input.SharedCaddy {
		var base map[string]any
		if err := yaml.Unmarshal([]byte(b.String()), &base); err != nil {
			return "", err
		}
		settings, err := settingsFromRuntime(base)
		if err != nil {
			return "", err
		}
		settings.Masquerade.WebMode = "auto"
		result, err := hy2web.Runtime(settings, base, input.PublicDomain, true)
		if err != nil {
			return "", err
		}
		raw, err := json.Marshal(result)
		return string(raw), err
	}
	return b.String(), nil
}
