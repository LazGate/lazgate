package provisioning

import (
	"os/exec"
	"strings"
	"testing"

	"laz/internal/common/agentlayout"
)

func TestAgentInstallNamespaces(t *testing.T) {
	for _, layout := range []agentlayout.Layout{agentlayout.Hysteria, agentlayout.Amnezia, agentlayout.Masque} {
		t.Run(layout.Name(), func(t *testing.T) {
			script := RenderAgentInstallScript(AgentInstallScriptInput{AgentDownloadBase: "https://example.com"}, layout.Name(), layout.Name(), "[Service]\nUser="+layout.Name())
			for _, want := range []string{layout.Config(), layout.StateDir(), layout.ConfigDir() + "/node.key", layout.Binary(), "/etc/systemd/system/" + layout.Unit(), "systemctl restart " + layout.Name()} {
				if !strings.Contains(script, want) {
					t.Fatalf("missing %q", want)
				}
			}
			command := exec.Command("sh", "-n")
			command.Stdin = strings.NewReader(script)
			if out, err := command.CombinedOutput(); err != nil {
				t.Fatalf("invalid install script: %s %v", out, err)
			}
		})
	}
}
