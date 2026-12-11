package hostfirewall

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"laz/internal/common/firewall"
)

// Both endpoints run in isolated network namespaces. An ingress-only datagram
// must not confirm a UDP port when the reply is filtered.
func TestExternalUDPPathDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_UFW_SYSTEMD_TEST_IMAGE")
	if image == "" {
		t.Skip("requires disposable Linux networking fixture")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "docker", "run", "-d", "--rm", "--privileged", "--network", "none", "--entrypoint", "sleep", image, "120").Output()
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(string(raw))
	defer exec.Command("docker", "rm", "-f", id).Run()
	run := func(ctx context.Context, script string) (string, error) {
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i", id, "sh", "-se")
		cmd.Stdin = strings.NewReader(script)
		output, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%w: %s", err, output)
		}
		return string(output), nil
	}
	_, err = run(ctx, `ip netns add client
ip link add server0 type veth peer name client0 netns client
ip addr add 192.0.2.1/24 dev server0
ip link set server0 up
ip -n client addr add 192.0.2.2/24 dev client0
ip -n client link set client0 up
python3 -u -c 'import socket
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM)
s.bind(("192.0.2.1",24444))
while True:
 data,addr=s.recvfrom(1024)
 s.sendto(data,addr)' </dev/null >/tmp/echo.log 2>&1 &
ip netns exec client python3 -c 'import socket,time
s=socket.socket(socket.AF_INET,socket.SOCK_DGRAM)
while True:
 s.sendto(b"probe",("192.0.2.1",24444))
 time.sleep(.2)' </dev/null >/tmp/client.log 2>&1 &
`)
	if err != nil {
		t.Fatal(err)
	}
	paths := []firewall.Requirement{{Flow: firewall.Flow{Family: firewall.IPv4, Direction: firewall.Incoming, Transport: firewall.UDP, Port: 24444}}}
	if err = ObserveVPNPackets(ctx, run, paths); err != nil {
		t.Fatal(err)
	}
	if _, err = run(ctx, "iptables -I OUTPUT -p udp --sport 24444 -j DROP"); err != nil {
		t.Fatal(err)
	}
	var unverified *UnobservedTraffic
	if err = ObserveVPNPackets(ctx, run, paths); !errors.As(err, &unverified) {
		t.Fatalf("expected unverified UDP response, got %v", err)
	}
}
