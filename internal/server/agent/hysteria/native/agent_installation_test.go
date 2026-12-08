package native

import (
	"laz/internal/common/util"
	"strings"
	"testing"

	hy2masquerade "laz/internal/common/protocol/hysteria/masquerade"
	agentprovisioning "laz/internal/server/agent/provisioning"
)

func TestInstallAgentScriptUsesSplitHysteriaArtifact(t *testing.T) {
	script := RenderAgentInstallScript(agentprovisioning.AgentInstallScriptInput{
		AgentDownloadBase: "https://example.com/download",
		AgentConfig:       "config: value",
		CAPEM:             "ca",
		ServerCAPEM:       "server-ca",
		NodeCertPEM:       "node-cert",
		NodeKeyPEM:        "node-key",
	})

	want := []string{
		`agent_asset="lazgate-hysteria-agent-linux-$asset_arch"`,
		`sudo usermod -a -G hysteria lazgate-hysteria-agent`,
		`curl -fsSL -o "$tmp/lazgate-hysteria-agent" 'https://example.com/download'/"$agent_asset"`,
		`grep " $agent_asset$" checksums.txt`,
		`sudo install -m 755 "$tmp/lazgate-hysteria-agent" /usr/local/bin/lazgate-hysteria-agent`,
		`/etc/lazgate-hysteria-agent/config.yaml`,
	}
	for _, needle := range want {
		if !strings.Contains(script, needle) {
			t.Fatalf("install script missing %q:\n%s", needle, script)
		}
	}
}

func TestHysteriaAgentUnitSupportsManagedFiles(t *testing.T) {
	unit := AgentUnit()
	if !strings.Contains(unit, "NoNewPrivileges=false") || !strings.Contains(unit, "ReadWritePaths=/var/lib/lazgate-hysteria-agent /etc/hysteria "+hy2masquerade.ManagedDirectory) {
		t.Fatal("agent sandbox blocks privileged file/runtime operations")
	}
	script := RenderAgentInstallScript(agentprovisioning.AgentInstallScriptInput{})
	if !strings.Contains(script, "sudo install -d -o root -g root -m 755 "+util.ShellQuote(hy2masquerade.ManagedDirectory)) {
		t.Fatal("managed root is not created before systemd starts")
	}
}
