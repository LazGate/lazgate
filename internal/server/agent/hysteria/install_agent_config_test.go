package hysteria

import (
	"gopkg.in/yaml.v3"
	cp "laz/generated/nodeproto/agentcommon"
	ac "laz/internal/agent/common"
	"laz/internal/common/protocol"
	"laz/internal/common/util"

	"strings"
	"testing"

	"laz/internal/server/agent/hysteria/native"
	agentprovisioning "laz/internal/server/agent/provisioning"
)

func TestAgentConfigAlwaysIncludesServerTrustAnchor(t *testing.T) {
	r := &runner{installer: NewInstaller(bootstrapSettingsStore{}), Input: InstallInput{ServerURL: "https://laz.example", AgentGRPCTarget: "laz.example:9443", TrafficStatsListen: "127.0.0.1:25413"}}
	config, err := r.AgentConfig(util.MustParse("00000000-0000-4000-8000-000000000001"), util.MustParse("00000000-0000-4000-8000-000000000002"), "hysteria2", "hysteria", "stats")
	if err != nil {
		t.Fatal(err)
	}
	var parsed ac.Config
	if err = yaml.Unmarshal([]byte(config), &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.AgentSettings.Value.GetRevision() != 17 || parsed.AgentSettings.Value.GetTelemetry().GetCollectionIntervalSeconds() != 300 || parsed.MTLS.CAFile != "/etc/lazgate-hysteria-agent/server-ca.crt" {
		t.Fatalf("bootstrap config: %+v", parsed)
	}

	if err := (native.New(native.Options{})).InstallAgent(nil, nil, agentprovisioning.AgentInstallScriptInput{}); err == nil || !strings.Contains(err.Error(), "server CA material is required") {
		t.Fatalf("expected missing server trust material rejection, got %v", err)
	}
}

type bootstrapSettingsStore struct{ InstallStore }

func (bootstrapSettingsStore) PrepareAgentSettings(util.UUID) (*cp.AgentSettings, error) {
	v := protocol.DefaultAgentSettings()
	v.Revision = 17
	v.Telemetry.CollectionIntervalSeconds = 300
	return v, nil
}
