package subscriptions

import (
	"encoding/json"
	"gopkg.in/yaml.v3"
	nativeawg "laz/internal/server/agent/amnezia/config"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestClashMiNetwork(t *testing.T) {
	if os.Getenv("LAZ_TEST_CLASHMI_NETWORK") != "1" {
		t.Skip("set LAZ_TEST_CLASHMI_NETWORK=1 for Docker TUN/TCP/UDP integration")
	}
	for _, obfs := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "salamander"}[obfs], func(t *testing.T) {
			p := model.ClientProfile{Config: model.RoutingConfig{Version: 1, Default: model.RouteVPN, Rules: []model.RoutingRule{
				{Match: model.MatchDomain, Value: "vpn.test", Action: model.RouteVPN},
				{Match: model.MatchSuffix, Value: "direct.test", Action: model.RouteDirect},
				{Match: model.MatchDomain, Value: "blocked.test", Action: model.RouteBlock},
				{Match: model.MatchDomain, Value: "exact.test", Action: model.RouteVPN},
				{Match: model.MatchSuffix, Value: "exact.test", Action: model.RouteBlock},
				{Match: model.MatchIP, Value: "198.19.0.3", Action: model.RouteDirect},
				{Match: model.MatchIP, Value: "198.19.0.6", Action: model.RouteBlock},
			}}}
			var out Export
			if err := (mihomoAdapter{}).Build(&out, model.Hysteria2NodeConfig{EndpointHost: "198.19.0.2", EndpointPort: 443, ObfsEnabled: obfs, ObfsType: "salamander", ObfsPassword: "test-obfs"}, util.New(), "test +/:@password", p); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			var config map[string]any
			if err := yaml.Unmarshal([]byte(out.Body), &config); err != nil {
				t.Fatal(err)
			}
			data, err := json.Marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "client.json"), data, 0600); err != nil {
				t.Fatal(err)
			}
			command := exec.Command("python3", "../../../deploy/dev/clashmi-karing-check/network.py", dir)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("network test: %v\n%s", err, output)
			} else {
				t.Log(string(output))
			}
		})
	}
}

func TestClashMiAWGNetwork(t *testing.T) {
	if os.Getenv("LAZ_TEST_CLASHMI_NETWORK") != "1" {
		t.Skip("set LAZ_TEST_CLASHMI_NETWORK=1 for isolated AWG 3.1 integration")
	}
	c := completeNodeConfig()
	c.NodeID = util.New()
	c.EndpointHost = "198.19.0.2"
	c.DNS = "10.8.1.1"
	var err error
	c.ServerPrivateKey, c.ServerPublicKey, err = nativeawg.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	private, public, err := nativeawg.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	psk, err := nativeawg.GeneratePresharedKey()
	if err != nil {
		t.Fatal(err)
	}
	c.HeaderProtectionKey, err = nativeawg.GeneratePresharedKey()
	if err != nil {
		t.Fatal(err)
	}
	c.ContentPaddingAddition = "0-20"
	c.TimingsJSON = `{"RekeyAfterTime":"100-120","RekeyTimeout":"4-6","RejectAfterTime":"180","KeepaliveTimeout":"10-12","MaxHandshakeAttempts":"7"}`
	c.RandomTrailers = true
	c.DisableCookies = true
	c.H1 = "100-110"
	c.I1 = "<b 0x0102><r 3><rc 4><rd 5><t>"
	c.I5 = ""
	m := model.AmneziaWGConnectionMaterial{ClientPrivateKey: private, ClientPublicKey: public, PresharedKey: psk, AssignedIPv4: "10.8.1.2"}
	p := model.ClientProfile{Config: model.RoutingConfig{Version: 1, Default: model.RouteVPN, Rules: []model.RoutingRule{
		{Match: model.MatchDomain, Value: "vpn.test", Action: model.RouteVPN},
		{Match: model.MatchSuffix, Value: "direct.test", Action: model.RouteDirect},
		{Match: model.MatchDomain, Value: "blocked.test", Action: model.RouteBlock},
		{Match: model.MatchDomain, Value: "exact.test", Action: model.RouteVPN},
		{Match: model.MatchSuffix, Value: "exact.test", Action: model.RouteBlock},
		{Match: model.MatchIP, Value: "198.19.0.3", Action: model.RouteDirect},
		{Match: model.MatchIP, Value: "198.19.0.6", Action: model.RouteBlock},
	}}}
	var out Export
	if err := (mihomoAdapter{}).BuildAmnezia(&out, c, m, p); err != nil {
		t.Fatal(err)
	}
	var config map[string]any
	if err = yaml.Unmarshal([]byte(out.Body), &config); err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.WriteFile(filepath.Join(dir, "client.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	conf, err := RenderClientConf(c, m)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, line := range strings.Split(conf, "\n") {
		key, _, _ := strings.Cut(line, " = ")
		switch key {
		case "DNS", "MTU", "Address", "Endpoint":
			continue
		case "PrivateKey":
			line = "PrivateKey = " + c.ServerPrivateKey
		case "PublicKey":
			line = "PublicKey = " + public
		case "AllowedIPs":
			line = "AllowedIPs = " + m.AssignedIPv4 + "/32"
		case "[Interface]":
			line += "\nListenPort = 51820"
		}
		lines = append(lines, line)
	}
	if err = os.WriteFile(filepath.Join(dir, "server.conf"), []byte(strings.Join(lines, "\n")), 0600); err != nil {
		t.Fatal(err)
	}
	command := exec.Command("python3", "../../../deploy/dev/clashmi-karing-check/network.py", dir)
	if output, err := command.CombinedOutput(); err != nil {
		t.Fatalf("AWG network: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}
