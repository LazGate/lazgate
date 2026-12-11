package provisioning

import (
	"context"
	"fmt"
	"laz/internal/common/hostfirewall"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"laz/internal/common/firewall"
)

// Use the released Hysteria binary and the real host packet observer. Docker
// publishes the new UDP port to the separate process running the panel check.
func TestHysteriaSalamanderReleaseDocker(t *testing.T) {
	linux, image := os.Getenv("LAZGATE_UFW_SYSTEMD_TEST_IMAGE"), os.Getenv("LAZGATE_HYSTERIA_PROBE_IMAGE")
	if linux == "" || image == "" {
		t.Skip("requires disposable Linux and Hysteria images")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	docker := func(args ...string) string {
		t.Helper()
		out, err := exec.CommandContext(ctx, "docker", args...).CombinedOutput()
		if err != nil {
			t.Fatalf("docker %s: %v: %s", args[0], err, out)
		}
		return strings.TrimSpace(string(out))
	}
	source := docker("create", image)
	defer exec.Command("docker", "rm", "-f", source).Run()
	u, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	port := u.LocalAddr().(*net.UDPAddr).Port
	u.Close()
	p := strconv.Itoa(port)
	target := docker("run", "-d", "--rm", "-p", "127.0.0.1:"+p+":"+p+"/udp", "--entrypoint", "sleep", linux, "80")
	defer exec.Command("docker", "rm", "-f", target).Run()
	binary := filepath.Join(t.TempDir(), "hysteria")
	docker("cp", source+":/usr/local/bin/hysteria", binary)
	docker("cp", binary, target+":/usr/local/bin/hysteria")
	run := func(ctx context.Context, s string) (string, error) {
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i", target, "sh", "-se")
		cmd.Stdin = strings.NewReader(s)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("container command: %w: %s", err, out)
		}
		return strings.TrimSpace(string(out)), nil
	}
	_, err = run(ctx, `umask 077
mkdir -p /etc/hysteria
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=fixture.test -keyout /tmp/key -out /tmp/cert >/dev/null 2>&1
cat >/etc/hysteria/config.yaml <<'YAML'
listen: 0.0.0.0:2443
tls:
  cert: /tmp/cert
  key: /tmp/key
auth:
  type: password
  password: fixture-login
obfs:
  type: salamander
  salamander:
    password: fixture-obfuscation
YAML
`)
	if err != nil {
		t.Fatal(err)
	}
	start := func(port int) {
		t.Helper()
		_, err := run(ctx, fmt.Sprintf(`sed -i 's/^listen:.*/listen: 0.0.0.0:%d/' /etc/hysteria/config.yaml
hysteria server -c /etc/hysteria/config.yaml </dev/null >/tmp/hysteria.log 2>&1 &
echo $! >/tmp/hysteria.pid
for i in $(seq 1 50); do ss -lun | grep -q ':%d ' && exit 0; sleep .1; done
cat /tmp/hysteria.log; exit 1`, port, port))
		if err != nil {
			t.Fatal(err)
		}
	}
	start(2443)
	flows, err := hostfirewall.InstalledHysteriaFlows(ctx, run, false, false)
	if err != nil {
		t.Fatal(err)
	}
	var before []firewall.PlanEntry
	for _, flow := range flows {
		flow.Component = "hysteria"
		before = append(before, firewall.PlanEntry{Requirement: flow})
	}
	if _, err = run(ctx, "kill $(cat /tmp/hysteria.pid)"); err != nil {
		t.Fatal(err)
	}
	start(port)
	if err = VerifyTargetPaths(ctx, run, []string{"hysteria"}, "127.0.0.1", before); err != nil {
		t.Fatal(err)
	}
	if _, err = run(ctx, "kill $(cat /tmp/hysteria.pid)"); err != nil {
		t.Fatal(err)
	}
	if err = VerifyTargetPaths(ctx, run, []string{"hysteria"}, "127.0.0.1", before); err == nil {
		t.Fatal("silent UDP port confirmed")
	}
}
