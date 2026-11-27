package cascade

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCascadeBinaryDocker(t *testing.T) {
	image, binary := os.Getenv("LAZGATE_CASCADE_DOCKER_IMAGE"), os.Getenv("LAZGATE_CASCADE_BINARY")
	if image == "" || binary == "" {
		t.Skip("set LAZGATE_CASCADE_DOCKER_IMAGE and LAZGATE_CASCADE_BINARY")
	}
	binary, err := filepath.Abs(binary)
	if err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(binary); err != nil || !info.Mode().IsRegular() {
		t.Fatalf("binary must be a regular file: %s (%v)", binary, err)
	}
	r, _ := fixture(t)
	// Prepare a local database; the isolated container must never download it.
	r.Run = func(context.Context, string) error { return nil }
	if _, err := r.Update(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--cap-add", "NET_ADMIN", "--entrypoint", "sh", "-i", "-v", binary+":/cascade-build:ro", "-v", r.root()+":/config", image, "-s")
	cmd.Stdin = strings.NewReader(`set -eu
install -m 755 /cascade-build /cascade
ip link add lz-awg-out type dummy
ip link set lz-awg-out up
ip link add awg0 type dummy
ip link set awg0 up
exec 9>/config/.lock
flock -x 9
/cascade --directory /config --lock-fd 9 update | grep -x /config/conf.json
flock -u 9
test -s /config/conf.json
cp /config/conf.json /config/previous.json
rm /config/participant.json
rm -r /config/countries
/cascade --directory /config apply /config/conf.json
if /cascade --directory /config update; then exit 1; fi
cmp /config/conf.json /config/previous.json
ip -4 route get 203.0.113.1 mark 0x20000000 | grep -q 'dev lz-awg-out'
rm /config/awg0.conf
/cascade --directory /config update
test -z "$(ipset list -name)"
`)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("binary workflow: %v\n%s", err, out)
	}
}

func TestLinuxRoutingDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_CASCADE_DOCKER_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_CASCADE_DOCKER_IMAGE to a local image with iproute2, iptables and ipset")
	}
	script, err := LinuxRoutingScript([]LinuxSource{{Name: "amnezia", Interface: "awg0", Policy: Policy{Default: Tunnel, Rules: []Rule{{Kind: Network, Values: []string{"192.0.2.0/24"}, Action: Direct}}}}}, nil, true)
	if err != nil {
		t.Fatal(err)
	}
	setup := "set -eu\nip link add lz-awg-out type dummy\nip link set lz-awg-out up\nip link add awg0 type dummy\nip link set awg0 up\n"
	verify := `ip -4 route get 203.0.113.1 mark 0x20000000 | grep -q 'dev lz-awg-out'
ip -6 route get 2001:db8::1 mark 0x20000000 | grep -q 'dev lz-awg-out'
ip link del lz-awg-out
if ip -4 route get 203.0.113.1 mark 0x20000000; then echo 'IPv4 fail-open' >&2; exit 1; fi
if ip -6 route get 2001:db8::1 mark 0x20000000; then echo 'IPv6 fail-open' >&2; exit 1; fi
`
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--cap-add", "NET_ADMIN", "--entrypoint", "sh", "-i", image, "-s")
	cmd.Stdin = strings.NewReader(setup + script + script + verify)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("routing test failed: %v\n%s", err, out)
	}
}

func TestLinuxCascadeTrafficDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_CASCADE_DOCKER_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_CASCADE_DOCKER_IMAGE to an Amnezia development image")
	}
	routing, err := LinuxRoutingScript([]LinuxSource{
		{Name: "amnezia", Interface: "awg0", Policy: Policy{Default: Tunnel}},
		{Name: "masque", Interface: "masque0", LocalUser: "masque", Policy: Policy{Default: Tunnel}},
	}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	setup := `set -eu
mkdir -p /dev/net
test -e /dev/net/tun || mknod /dev/net/tun c 10 200
useradd -m masque
ip netns add exit
ip netns add client
ip link add wan type veth peer name wan-b
ip link set wan-b netns exit
ip addr add 192.0.2.1/24 dev wan
ip link set wan up
ip -n exit addr add 192.0.2.2/24 dev wan-b
ip -n exit link set wan-b up
ip -n exit link set lo up
ip -n exit addr add 198.51.100.10/32 dev lo
ip route add 198.51.100.10/32 via 192.0.2.2
ip link add awg0 type veth peer name client0
ip link set client0 netns client
ip addr add 10.8.1.1/24 dev awg0
ip link set awg0 up
ip -n client addr add 10.8.1.2/24 dev client0
ip -n client link set client0 up
ip -n client link set lo up
ip -n client route add default via 10.8.1.1
sysctl -q -w net.ipv4.ip_forward=1
awg genkey > /tmp/a.key
awg genkey > /tmp/b.key
apub=$(awg pubkey < /tmp/a.key)
bpub=$(awg pubkey < /tmp/b.key)
amneziawg-go -f lz-awg-out >/tmp/a.log 2>&1 &
ip netns exec exit amneziawg-go -f wgexit >/tmp/b.log 2>&1 &
for i in $(seq 1 50); do
 if ip link show lz-awg-out >/dev/null 2>&1 && ip -n exit link show wgexit >/dev/null 2>&1; then break; fi
 sleep 0.1
done
ip addr add 10.200.0.2/32 dev lz-awg-out
ip link set lz-awg-out up
ip -n exit addr add 10.200.0.1/24 dev wgexit
ip -n exit link set wgexit up
awg set lz-awg-out private-key /tmp/a.key peer "$bpub" allowed-ips 0.0.0.0/0 endpoint 192.0.2.2:51820 persistent-keepalive 1
ip netns exec exit awg set wgexit private-key /tmp/b.key listen-port 51820 peer "$apub" allowed-ips 10.200.0.2/32
openssl req -x509 -newkey rsa:2048 -nodes -keyout /tmp/key.pem -out /tmp/cert.pem -subj /CN=localhost -days 1 >/dev/null 2>&1
ip netns exec exit openssl s_server -accept 28443 -cert /tmp/cert.pem -key /tmp/key.pem -www >/tmp/target.log 2>&1 &
sleep 1
`
	verify := `ip netns exec client curl -ksSf --max-time 5 https://198.51.100.10:28443/ >/dev/null
su -s /bin/sh masque -c 'curl -ksSf --max-time 5 https://198.51.100.10:28443/ >/dev/null'
awg show lz-awg-out transfer | awk '{if ($2 > 0 && $3 > 0) ok=1} END {exit !ok}'
ip link del lz-awg-out
if su -s /bin/sh masque -c 'curl -ksSf --max-time 2 https://198.51.100.10:28443/ >/dev/null'; then echo 'MASQUE failed open'; exit 1; fi
if ip netns exec client curl -ksSf --max-time 2 https://198.51.100.10:28443/ >/dev/null; then echo 'Amnezia failed open'; exit 1; fi
# The host itself was not enrolled implicitly and still has direct connectivity.
curl -ksSf --max-time 5 https://198.51.100.10:28443/ >/dev/null
`
	masqueBinary := os.Getenv("LAZGATE_CASCADE_MASQUE_BINARY")
	if masqueBinary != "" {
		setup += `hash=$(printf test-pass | /test-masque hash-password)
chmod 644 /tmp/key.pem
install -d -o masque -g masque -m 700 /tmp/masque-run
cat > /tmp/masque.toml <<EOF
[tls]
cert_path = "/tmp/cert.pem"
key_path = "/tmp/key.pem"
[[listeners]]
listen_addr = "127.0.0.1:24445"
transport = "http2"
[listeners.auth]
enabled = true
mode = "basic"
[[listeners.auth.users]]
id = "b4309c47-55a8-5f4a-900f-821896e447a1"
username = "test"
password_hash = "$hash"
[tcp_proxy]
enabled = true
allow_targets = ["0.0.0.0/0"]
deny_targets = []
[udp_proxy]
enabled = false
[ip_proxy]
enabled = false
EOF
su -s /bin/sh masque -c '/test-masque -c /tmp/masque.toml --status-socket /tmp/masque-run/status.sock' >/tmp/masque.log 2>&1 &
sleep 1
`
		probe := "curl -ksSf --max-time 5 --proxy-insecure --proxy-http2 -x https://127.0.0.1:24445 --proxy-user test:test-pass https://198.51.100.10:28443/ >/dev/null"
		verify = strings.Replace(verify, "ip link del lz-awg-out", probe+" || { cat /tmp/masque.log; exit 1; }\nip link del lz-awg-out\nif "+probe+"; then echo 'MASQUE CONNECT failed open'; exit 1; fi", 1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	args := []string{"run", "--rm", "--network", "none", "--privileged", "--entrypoint", "sh", "-i"}
	if masqueBinary != "" {
		args = append(args, "-v", masqueBinary+":/test-masque:ro")
	}
	args = append(args, image, "-s")
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = strings.NewReader(setup + routing + verify)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cascade traffic: %v\n%s", err, out)
	}
}
