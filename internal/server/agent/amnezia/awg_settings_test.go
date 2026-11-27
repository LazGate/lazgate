package amnezia

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"laz/internal/common/util"
	amneziasettings "laz/internal/server/agent/amnezia/settings"
	nativeawg "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/common/model"
)

func TestAWGHandoffAppliesInstallationSettingsWithoutReplacingServerIdentity(t *testing.T) {
	private, public, err := nativeawg.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	oldKey, err := nativeawg.GeneratePresharedKey()
	if err != nil {
		t.Fatal(err)
	}
	newKey, err := nativeawg.GeneratePresharedKey()
	if err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf("[Interface]\nPrivateKey = %s\nHeaderProtectionKey = %s\nAddress = 10.8.1.1/24\nListenPort = 51820\nMTU = 1280\nJc = 4\nJmin = 40\nJmax = 70\nS1 = 12\nS2 = 12\nS3 = 12\nS4 = 12\nH1 = 1\nH2 = 2\nH3 = 3\nH4 = 4\n", private, oldKey)
	settings := &amneziasettings.Input{EndpointHost: "vpn.example.com", EndpointPort: 51820, DNS: "9.9.9.9", ServerIPv4: "10.8.1.254", Prefix: 24, MTU: 1280, Keepalive: 30, JC: 5, JMin: 40, JMax: 70, S1: 32, S2: 48, S3: 16, S4: 16, H1: "100-200", H2: "2", H3: "3", H4: "4", I1: "<r 8>", HeaderKey: &newKey, RouteMode: "all", IPv6Mode: "off", Timings: map[string]string{"RekeyTimeout": "2-5"}}
	s := AWGState{Input: AWGInstallInput{Settings: settings, EndpointHost: "vpn.example.com", ListenPort: 51820, Subnet: "10.8.1.0/24"}, Identity: InstallationIdentity{NodeID: testUUID("node")}, Deadline: time.Now().Add(time.Hour)}
	i := &Installer{awgExecute: func(context.Context, AWGState, string) (string, error) { return raw, nil }}
	s.Input.OutgoingIPv6 = "off"
	result, err := i.ExecuteAWGStep(context.Background(), "awg.install.handoff", s)
	if err != nil {
		t.Fatal(err)
	}
	c := result.State.Config
	if c.NodeID != testUUID("node") || c.ServerPrivateKey != private || c.ServerPublicKey != public || c.HeaderProtectionKey != newKey || c.I1 != "<r 8>" || c.H1 != "100-200" || c.ServerIPv4 != "10.8.1.254" || c.DNS != "9.9.9.9" {
		t.Fatal("settings or server identity lost")
	}
	settings.HeaderKey = nil
	result, err = i.ExecuteAWGStep(context.Background(), "awg.install.handoff", s)
	if err != nil {
		t.Fatal(err)
	}
	if result.State.Config.HeaderProtectionKey != oldKey {
		t.Fatal("installer key not preserved")
	}
	s.Input.OutgoingIPv6 = "auto"
	settings.IPv6Mode = "all"
	probes := 0
	i.awgExecute = func(_ context.Context, _ AWGState, script string) (string, error) {
		if script == "ip -j -6 address show scope global" {
			probes++
			return `[{"addr_info":[{"local":"2606:4700::1"}]}]`, nil
		}
		if strings.Contains(script, "IPV6_UNAVAILABLE") {
			probes++
			return "IPV6_OK", nil
		}
		return raw, nil
	}
	result, err = i.ExecuteAWGStep(context.Background(), "awg.install.handoff", s)
	if err != nil || !result.State.Config.OutgoingIPv6 || !strings.Contains(result.State.Config.ClientRouteAllowedIPs, "::/0") || probes != 2 {
		t.Fatal(result.State.Config, err, probes)
	}
	result, err = i.ExecuteAWGStep(context.Background(), "awg.install.handoff", result.State)
	if err != nil || probes != 2 || !result.State.Config.OutgoingIPv6 {
		t.Fatal("resolved mode was lost on retry", err, probes)
	}
}

type waitSettingsStore struct{ InstallStore }

func (waitSettingsStore) GetNodeRuntime(util.UUID) (model.NodeRuntime, error) {
	return model.NodeRuntime{AgentStatus: "online", ServiceStatus: "active", LastHeartbeatAt: time.Now()}, nil
}

func TestAWGInstallationSchedulesAcknowledgedSettingsStep(t *testing.T) {
	s := AWGState{Input: AWGInstallInput{Settings: &amneziasettings.Input{}}, Identity: InstallationIdentity{NodeID: testUUID("node")}, Deadline: time.Now().Add(time.Hour)}
	result, err := NewInstaller(waitSettingsStore{}).ExecuteAWGStep(context.Background(), "awg.install.wait_agent", s)
	if err != nil || result.Next != AWGApplySettingsStep {
		t.Fatalf("next=%s err=%v", result.Next, err)
	}
}
