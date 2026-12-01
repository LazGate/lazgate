package amnezia

import (
	cp "laz/generated/nodeproto/agentcommon"
	ac "laz/internal/agent/common"
	"laz/internal/common/protocol"
	"laz/internal/common/util"

	"encoding/base64"
	"os/exec"
	"strings"
	"testing"

	yaml "gopkg.in/yaml.v3"

	"laz/internal/server/agent/amnezia/native"
)

func TestAWGAgentInstallerUsesStructuredConfiguration(t *testing.T) {
	s := AWGState{ServerURL: "https://panel.example", AgentTarget: "panel.example:9443", DownloadBase: "https://downloads.example/v1"}
	s.Identity.NodeID = testUUID("node-id")
	s.Identity.InstallationID = testUUID("installation-id")
	input, err := agentSetup(s, "server-ca", bootstrapSettingsStore{})
	if err != nil {
		t.Fatal(err)
	}
	script := native.RenderAgentInstallScript(input)
	cmd := exec.Command("sh", "-n")
	cmd.Stdin = strings.NewReader(script)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("agent script: %s %v", out, err)
	}
	if strings.Contains(script, "hysteria2:") || strings.Contains(script, "lazgate-hysteria-agent") || strings.Contains(script, "h2-laz-agent") {
		t.Fatal("AWG installer depends on Hysteria string substitutions")
	}
	config := input.AgentConfig
	if !strings.Contains(script, base64.StdEncoding.EncodeToString([]byte(config+"\n"))) {
		t.Fatal("missing encoded agent config")
	}
	var actual ac.Config
	if err := yaml.Unmarshal([]byte(config), &actual); err != nil {
		t.Fatal(err)
	}
	if actual.AgentSettings.Value.GetRevision() != 17 || actual.AgentSettings.Value.GetTelemetry().GetCollectionIntervalSeconds() != 300 {
		t.Fatal("bootstrap settings missing")
	}
	var parsed map[string]any
	if err := yaml.Unmarshal([]byte(config), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed["node_id"] != s.Identity.NodeID.String() || parsed["agent_type"] != "amneziawg" || parsed["amneziawg"] == nil || parsed["hysteria2"] != nil {
		t.Fatal("invalid AWG agent config")
	}
}

type bootstrapSettingsStore struct{ InstallStore }

func (bootstrapSettingsStore) PrepareAgentSettings(util.UUID) (*cp.AgentSettings, error) {
	v := protocol.DefaultAgentSettings()
	v.Revision = 17
	v.Telemetry.CollectionIntervalSeconds = 300
	return v, nil
}
