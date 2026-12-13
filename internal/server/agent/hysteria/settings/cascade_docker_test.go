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
	"laz/internal/common/util"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/common/model"
)

// Exercises the actual pinned fork, including its embedded client and ACL parser.
func TestCascadeHysteriaDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_CASCADE_HYSTERIA_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_CASCADE_HYSTERIA_IMAGE to the local Hysteria image")
	}
	base := "listen: 127.0.0.1:24444\ntls:\n  cert: /tmp/cert.pem\n  key: /tmp/key.pem\nauth:\n  type: password\n  password: client-pass\n"
	rendered, err := CascadeConfiguration([]byte(base), cascade.Policy{Default: cascade.Tunnel, Rules: []cascade.Rule{{Kind: cascade.Network, Values: []string{"127.0.0.3/32"}, Action: cascade.Direct}}}, nil)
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
	cfg.ACLRules = []string{"reject(127.0.0.2/32)"}
	rendered, err = document.Render(cfg, "localhost", false)
	if err != nil {
		t.Fatal(err)
	}
	id := util.New()
	outgoing, err := CascadeClient(model.Hysteria2NodeConfig{EndpointHost: "127.0.0.1", EndpointPort: 24443,
		SettingsJSON: `{"quic":{"initStreamReceiveWindow":4194304,"maxStreamReceiveWindow":16777216,"initConnReceiveWindow":16777216,"maxConnReceiveWindow":33554432,"maxIdleTimeout":"45s","disablePathMTUDiscovery":true},"congestion":{"type":"bbr","bbrProfile":"aggressive"}}`}, id, model.Hysteria2ConnectionMaterial{Password: "exit-pass"})
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"source.yaml":   string(rendered),
		"exit.yaml":     strings.ReplaceAll(strings.ReplaceAll(base, "24444", "24443"), "client-pass", id.String()+":exit-pass"),
		"outgoing.yaml": outgoing,
		"client.yaml":   "server: 192.0.2.1:24444\nauth: client-pass\ntls:\n  insecure: true\n",
	}
	var script strings.Builder
	script.WriteString("set -eu\nopenssl req -x509 -newkey rsa:2048 -nodes -keyout /tmp/key.pem -out /tmp/cert.pem -subj /CN=localhost -addext subjectAltName=IP:127.0.0.1 -days 1 >/dev/null 2>&1\n")
	for name, value := range files {
		script.WriteString("printf '%s' '" + base64.StdEncoding.EncodeToString([]byte(value)) + "' | base64 -d > /tmp/" + name + "\n")
	}
	script.WriteString(`apt-get update -qq
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw nftables iproute2 >/tmp/hy-cascade-apt.log 2>&1 || { cat /tmp/hy-cascade-apt.log; exit 1; }
ip netns add hy-client
ip link add hy-listener type veth peer name hy-peer netns hy-client
ip addr add 192.0.2.1/30 dev hy-listener
ip link set hy-listener up
ip -n hy-client addr add 192.0.2.2/30 dev hy-peer
ip -n hy-client link set hy-peer up
ip -n hy-client link set lo up
ufw default deny incoming
ufw allow in on hy-listener proto udp from 192.0.2.2 to 192.0.2.1 port 24444
ufw --force enable
openssl s_server -accept 28080 -cert /tmp/cert.pem -key /tmp/key.pem -www >/tmp/target.log 2>&1 &
hysteria server -c /tmp/exit.yaml >/tmp/exit.log 2>&1 &
exit_pid=$!
sleep 1
SSL_CERT_FILE=/tmp/cert.pem hysteria server -c /tmp/source.yaml --client-config /tmp/outgoing.yaml >/tmp/source.log 2>&1 &
ready=0
for i in $(seq 1 15); do
 if ip netns exec hy-client timeout 3 hysteria -c /tmp/client.yaml ping 127.0.0.1:28080 >/tmp/ping.log 2>&1; then ready=1; break; fi
 sleep 1
done
if test "$ready" = 0; then cat /tmp/exit.log /tmp/source.log /tmp/ping.log; exit 1; fi
if ip netns exec hy-client timeout 6 hysteria -c /tmp/client.yaml ping 127.0.0.2:28080; then
 echo 'Cascade bypassed the Hysteria ACL'; exit 1
fi
kill "$exit_pid"
wait "$exit_pid" || true
sleep 1
if ip netns exec hy-client timeout 8 hysteria -c /tmp/client.yaml ping 127.0.0.1:28080 >/tmp/ping.log 2>&1; then
 echo 'Cascade fell back to direct after exit stopped'; cat /tmp/source.log /tmp/ping.log; exit 1
fi
ufw reload
ip netns exec hy-client timeout 8 hysteria -c /tmp/client.yaml ping 127.0.0.3:28080
`)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--privileged", "--entrypoint", "sh", "-i", image, "-s")
	cmd.Stdin = strings.NewReader(script.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Hysteria cascade: %v\n%s", err, out)
	}
}
