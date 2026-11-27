package native

import (
	hy2config "laz/internal/common/protocol/hysteria/config"
	"strings"
	"testing"
)

func TestConfigurationDecodePreservesNativeFields(t *testing.T) {
	original := []byte("# retain raw bytes for rollback\ntls:\n  cert: /cert.pem\n  key: /key.pem\nmasquerade:\n  type: file\n  file:\n    dir: /old/site\nauth:\n  type: password\n  password: keep-me\n")
	before := string(original)
	cfg, err := DecodeConfiguration(original)
	if err != nil || cfg.ACME || cfg.CertificatePath != "/cert.pem" || cfg.MasqueradeDirectory != "/old/site" {
		t.Fatalf("decode: %+v %v", cfg, err)
	}
	settings := hy2config.Defaults()
	raw, err := cfg.Render(settings, "vpn.example.com", false)
	if err != nil || !strings.Contains(string(raw), "keep-me") || !strings.Contains(string(raw), "/key.pem") || string(original) != before {
		t.Fatalf("render: %s %v", raw, err)
	}
	for _, invalid := range []string{"", "[broken"} {
		if _, err := DecodeConfiguration([]byte(invalid)); err == nil {
			t.Fatalf("accepted %q", invalid)
		}
	}
	cfg, err = DecodeConfiguration([]byte("acme: null\n"))
	if err != nil || !cfg.ACME {
		t.Fatalf("ACME presence semantics changed: %+v %v", cfg, err)
	}
}
