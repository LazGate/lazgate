package common

import (
	"path/filepath"
	"testing"

	"laz/internal/common/agentlayout"
)

func TestStateDefaultsUseProtocolNamespace(t *testing.T) {
	seen := map[string]bool{}
	for kind, layout := range map[string]agentlayout.Layout{"hysteria2": agentlayout.Hysteria, "amneziawg": agentlayout.Amnezia, "masque": agentlayout.Masque} {
		cfg := WithCommonDefaults(Config{AgentType: kind})
		if cfg.StatePath != filepath.Join(layout.StateDir(), "state.db") || cfg.TransportPath != filepath.Join(layout.StateDir(), "transport.db") || seen[cfg.StatePath] {
			t.Fatal("agent storage is not isolated", kind, cfg.StatePath, cfg.TransportPath)
		}
		seen[cfg.StatePath] = true
	}
	cfg := WithCommonDefaults(Config{AgentType: "masque", StatePath: "/custom/state.db"})
	if cfg.StatePath != "/custom/state.db" || cfg.TransportPath != "/custom/transport.db" {
		t.Fatal("explicit storage location was ignored")
	}
}
