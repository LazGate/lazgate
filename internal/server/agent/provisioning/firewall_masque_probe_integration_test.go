package provisioning

import (
	"context"
	"fmt"
	"laz/internal/common/hostfirewall"
	"net/netip"

	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"laz/internal/common/firewall"
)

// The two images provide normal Linux networking tools and the pinned MASQUE
// binaries. Both the verifier and the echo target run without Internet access.
func TestIdleMixedMasqueProbesDocker(t *testing.T) {
	linux, image := os.Getenv("LAZGATE_UFW_SYSTEMD_TEST_IMAGE"), os.Getenv("LAZGATE_MASQUE_PROBE_IMAGE")
	if linux == "" || image == "" {
		t.Skip("requires disposable Linux and MASQUE images")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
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
	target := docker("run", "-d", "--rm", "--privileged", "--network", "none", "--entrypoint", "sleep", linux, "140")
	defer exec.Command("docker", "rm", "-f", target).Run()
	dir := t.TempDir()
	for _, name := range []string{"laz-masque-server", "laz-masque-probe"} {
		path := "/usr/local/bin/" + name
		docker("cp", source+":"+path, filepath.Join(dir, name))
		docker("cp", filepath.Join(dir, name), target+":"+path)
	}
	run := func(ctx context.Context, s string) (string, error) {
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i", target, "sh", "-se")
		cmd.Stdin = strings.NewReader(s)
		out, err := cmd.CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("%w: %s", err, out)
		}
		return strings.TrimSpace(string(out)), nil
	}
	_, err := run(ctx, `set -eu
install -d -m700 /etc/lazgate-probes /etc/masque
ip netns add destination
ip link add probe-wan type veth peer name eth0 netns destination
ip addr add 192.0.2.1/24 dev probe-wan
ip link set probe-wan up
ip -n destination link set eth0 up
ip -n destination addr add 192.0.2.2/24 dev eth0
ip -n destination route add default via 192.0.2.1
sysctl -qw net.ipv4.ip_forward=1
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=fixture.test -addext subjectAltName=DNS:fixture.test -keyout /tmp/key -out /etc/lazgate-probes/masque-ca.pem >/dev/null 2>&1
chmod 600 /etc/lazgate-probes/masque-ca.pem
hash=$(printf fixture-password | laz-masque-server hash-password)
cat >/etc/masque/masque.toml <<CONFIG
[tls]
cert_path="/etc/lazgate-probes/masque-ca.pem"
key_path="/tmp/key"
[[listeners]]
listen_addr="127.0.0.1:24445"
transport="http3"
[listeners.auth]
enabled=true
mode="basic"
[[listeners.auth.users]]
id="b4309c47-55a8-5f4a-900f-821896e447a1"
username="test"
password_hash="$hash"
[tcp_proxy]
enabled=true
allow_targets=["192.0.2.2/32"]
deny_targets=["::/0"]
[udp_proxy]
enabled=true
allow_targets=["192.0.2.2/32"]
deny_targets=["::/0"]
[ip_proxy]
enabled=true
require_tun=true
tun_name="masque0"
ipv4_pool="10.89.0.0/24"
allow_targets=["192.0.2.2/32"]
deny_targets=["::/0"]
CONFIG
python3 - <<'PY'
import json
target=dict(address='192.0.2.2',port=28444,mode='echo')
with open('/etc/lazgate-probes/masque.json','w') as f:
 json.dump(dict(server_name='fixture.test',username='test',password='fixture-password',targets={k+'/4':[target] for k in ('ip','tcp','udp')}),f)
PY
chmod 600 /etc/lazgate-probes/masque.json
cat >/tmp/echo.py <<'PY'
import asyncio
class Echo(asyncio.DatagramProtocol):
 def connection_made(self,transport): self.transport=transport
 def datagram_received(self,data,peer): self.transport.sendto(data,peer)
async def tcp(reader,writer):
 while data:=await reader.read(4096):
  writer.write(data)
  await writer.drain()
 writer.close()
async def main():
 await asyncio.get_running_loop().create_datagram_endpoint(Echo,local_addr=('192.0.2.2',28444))
 server=await asyncio.start_server(tcp,'192.0.2.2',28444)
 await server.serve_forever()
asyncio.run(main())
PY
ip netns exec destination python3 /tmp/echo.py </dev/null >/tmp/echo.log 2>&1 &
laz-masque-server -c /etc/masque/masque.toml --status-socket /tmp/masque.sock </dev/null >/tmp/server.log 2>&1 &
for i in $(seq 1 50); do ip link show masque0 >/dev/null 2>&1 && break; sleep .1; done
ip route replace 10.89.0.0/24 dev masque0 || { cat /tmp/server.log; exit 1; }
`)
	if err != nil {
		t.Fatal(err)
	}
	// The address and port are private to this namespace. No subscribers or background traffic.
	reqs := []firewall.Requirement{{Component: "masque", Flow: firewall.Flow{Direction: firewall.Routed, Family: firewall.IPv4, Input: "masque0", Output: "probe-wan", Source: netip.MustParsePrefix("10.89.0.0/24")}}}
	if err = hostfirewall.VerifyRunningTransit(ctx, run, reqs); err != nil {
		t.Fatal(err)
	}
	if err = hostfirewall.VerifyExistingProxyTraffic(ctx, run, reqs); err != nil {
		t.Fatal(err)
	}
	for _, proto := range []string{"tcp", "udp"} {
		rule := " OUTPUT -o probe-wan -p " + proto + " --dport 28444 -j DROP"
		if _, err = run(ctx, "iptables -I"+rule); err != nil {
			t.Fatal(err)
		}
		if err = hostfirewall.VerifyRunningTransit(ctx, run, reqs); err != nil {
			t.Fatalf("CONNECT-IP failed with %s OUTPUT blocked: %v", proto, err)
		}
		if err = hostfirewall.VerifyExistingProxyTraffic(ctx, run, reqs); err == nil || !strings.Contains(err.Error(), proto+"/4") {
			t.Fatalf("missing %s failure: %v", proto, err)
		}
		if _, err = run(ctx, "iptables -D"+rule); err != nil {
			t.Fatal(err)
		}
	}
}
