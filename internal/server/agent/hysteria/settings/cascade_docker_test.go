package hysteriasettings

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"laz/internal/agent/hysteria/native"
	hyconfig "laz/internal/common/protocol/hysteria/config"
	"laz/internal/server/agent/common/cascade"
)

// Exercises the actual pinned fork, including its embedded client and ACL parser.
func TestCascadeHysteriaDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_CASCADE_HYSTERIA_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_CASCADE_HYSTERIA_IMAGE to the local Hysteria image")
	}
	base := "listen: 127.0.0.1:24444\ntls:\n  cert: /tmp/cert.pem\n  key: /tmp/key.pem\nauth:\n  type: password\n  password: client-pass\n"
	rendered, err := CascadeConfiguration([]byte(base), cascade.Policy{Default: cascade.Tunnel}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the same rendering used by an ordinary settings update before
	// testing the actual fork's cascade connection and fail-closed behaviour.
	document, err := native.DecodeConfiguration(rendered)
	if err != nil {
		t.Fatal(err)
	}
	cfg := hyconfig.Defaults()
	cfg.ListenPort = 24444
	cfg.ProtectInternal = false
	cfg.ACLRules = []string{"reject(192.0.2.0/24)"}
	rendered, err = document.Render(cfg, "localhost", false)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"source.yaml":   string(rendered),
		"exit.yaml":     strings.ReplaceAll(strings.ReplaceAll(base, "24444", "24443"), "client-pass", "exit-pass"),
		"outgoing.yaml": "server: 127.0.0.1:24443\nauth: exit-pass\nlazy: false\ntls:\n  insecure: true\n",
		"client.yaml":   "server: 127.0.0.1:24444\nauth: client-pass\ntls:\n  insecure: true\n",
	}
	var script strings.Builder
	script.WriteString("set -eu\nopenssl req -x509 -newkey rsa:2048 -nodes -keyout /tmp/key.pem -out /tmp/cert.pem -subj /CN=localhost -days 1 >/dev/null 2>&1\n")
	for name, value := range files {
		script.WriteString("printf '%s' '" + base64.StdEncoding.EncodeToString([]byte(value)) + "' | base64 -d > /tmp/" + name + "\n")
	}
	script.WriteString(`openssl s_server -accept 28080 -cert /tmp/cert.pem -key /tmp/key.pem -www >/tmp/target.log 2>&1 &
hysteria server -c /tmp/exit.yaml >/tmp/exit.log 2>&1 &
exit_pid=$!
sleep 1
hysteria server -c /tmp/source.yaml --client-config /tmp/outgoing.yaml >/tmp/source.log 2>&1 &
ready=0
for i in $(seq 1 15); do
 if timeout 3 hysteria -c /tmp/client.yaml ping 127.0.0.1:28080 >/tmp/ping.log 2>&1; then ready=1; break; fi
 sleep 1
done
if test "$ready" = 0; then cat /tmp/exit.log /tmp/source.log /tmp/ping.log; exit 1; fi
kill "$exit_pid"
wait "$exit_pid" || true
sleep 1
if timeout 8 hysteria -c /tmp/client.yaml ping 127.0.0.1:28080 >/tmp/ping.log 2>&1; then
 echo 'Cascade fell back to direct after exit stopped'; cat /tmp/source.log /tmp/ping.log; exit 1
fi
`)
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--entrypoint", "sh", "-i", image, "-s")
	cmd.Stdin = strings.NewReader(script.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Hysteria cascade: %v\n%s", err, out)
	}
}
