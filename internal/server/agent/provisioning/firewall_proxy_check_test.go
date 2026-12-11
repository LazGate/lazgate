package provisioning

import (
	"context"
	"fmt"
	"laz/internal/common/hostfirewall"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"

	"laz/internal/common/firewall"
)

func TestVerifyExistingProxyTrafficSamplesAuthenticatedClientBytes(t *testing.T) {
	var count atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/traffic" || r.Header.Get("Authorization") != "fixture-secret" {
			http.Error(w, "denied", 403)
			return
		}
		n := count.Add(1)
		fmt.Fprintf(w, `{"fixture-client":{"rx":%d,"tx":%d}}`, n, n)
	}))
	defer server.Close()
	run := func(ctx context.Context, script string) (string, error) {
		if strings.Contains(script, "LAZGATE_NATIVE_PROBE") {
			return "UNAVAILABLE", nil
		}
		if script == firewall.InspectPublicIPv6 {
			return "GLOBAL6: no", nil
		}
		if strings.Contains(script, "LAZGATE_PROXY_TRAFFIC") {
			cmd := exec.CommandContext(ctx, "sh", "-se")
			cmd.Stdin = strings.NewReader(script)
			raw, err := cmd.CombinedOutput()
			if err != nil {
				return "", fmt.Errorf("read statistics: %w: %s", err, raw)
			}
			return string(raw), nil
		}
		return "listen: ':7443'\noutbounds:\n- type: http\n  http: {url: 'http://192.0.2.1:8080'}\ntrafficStats:\n  listen: " + strings.TrimPrefix(server.URL, "http://") + "\n  secret: fixture-secret\n", nil
	}
	if err := hostfirewall.VerifyExistingProxyTraffic(t.Context(), run, []firewall.Requirement{{Component: "hysteria"}}); err != nil || count.Load() < 2 {
		t.Fatal(err, count.Load())
	}
}
