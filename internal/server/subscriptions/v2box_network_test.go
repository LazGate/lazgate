package subscriptions

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestV2BoxNetwork(t *testing.T) {
	if os.Getenv("LAZ_TEST_XRAY_LINUX") == "" || os.Getenv("LAZ_TEST_HYSTERIA_LINUX") == "" {
		t.Skip("set LAZ_TEST_XRAY_LINUX and LAZ_TEST_HYSTERIA_LINUX for Docker integration")
	}
	for _, obfs := range []bool{false, true} {
		t.Run(map[bool]string{false: "plain", true: "salamander"}[obfs], func(t *testing.T) {
			dir := t.TempDir()
			id := util.New()
			for _, fallback := range []model.RouteAction{model.RouteVPN, model.RouteDirect, model.RouteBlock} {
				p := model.ClientProfile{Config: model.RoutingConfig{Version: 1, Default: fallback, Rules: []model.RoutingRule{
					{Match: model.MatchDomain, Value: "vpn.test", Action: model.RouteVPN},
					{Match: model.MatchSuffix, Value: "direct.test", Action: model.RouteDirect},
					{Match: model.MatchDomain, Value: "blocked.test", Action: model.RouteBlock},
					{Match: model.MatchDomain, Value: "exact.test", Action: model.RouteVPN},
					{Match: model.MatchSuffix, Value: "exact.test", Action: model.RouteBlock},
					{Match: model.MatchIP, Value: "198.19.0.3", Action: model.RouteDirect},
					{Match: model.MatchIP, Value: "198.19.0.6", Action: model.RouteBlock},
					{Match: model.MatchDomain, Value: "ip-first.test", Action: model.RouteVPN},
				}}}
				var out Export
				if err := (v2boxJSONAdapter{}).Build(&out, model.Hysteria2NodeConfig{EndpointHost: "hy2.test", EndpointPort: 443, ObfsEnabled: obfs, ObfsType: "salamander", ObfsPassword: "test-obfs"}, id, "test +/:@password", p); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, string(fallback)+".json"), []byte(out.Body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			if output, err := exec.Command("python3", "../../../deploy/dev/hy2-client-check/v2box.py", dir).CombinedOutput(); err != nil {
				t.Fatalf("network test: %v\n%s", err, output)
			} else {
				t.Log(string(output))
			}
		})
	}
}
