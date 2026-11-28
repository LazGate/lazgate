package subscriptions

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestSingBoxNetwork(t *testing.T) {
	if os.Getenv("LAZ_TEST_HY2_NETWORK") != "1" {
		t.Skip("set LAZ_TEST_HY2_NETWORK=1 for Docker TUN/TCP/UDP integration")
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
			if err := (singBoxAdapter{}).Build(&out, model.Hysteria2NodeConfig{EndpointHost: "198.19.0.2", EndpointPort: 443, ObfsEnabled: obfs, ObfsType: "salamander", ObfsPassword: "test-obfs"}, util.New(), "test +/:@password", p); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "client.json"), []byte(out.Body), 0600); err != nil {
				t.Fatal(err)
			}
			command := exec.Command("python3", "../../../deploy/dev/hy2-client-check/check.py", dir)
			if output, err := command.CombinedOutput(); err != nil {
				t.Fatalf("network test: %v\n%s", err, output)
			} else {
				t.Log(string(output))
			}
		})
	}
}
