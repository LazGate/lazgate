package cascade

import (
	"context"
	"net/netip"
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

func TestTransportPolicyDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_CASCADE_DOCKER_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_CASCADE_DOCKER_IMAGE to a local image with iproute2, iptables and ipset")
	}
	awg := LinuxSource{Name: "amnezia", Interface: "awg0", Policy: Policy{Default: Tunnel}}
	masque := LinuxSource{Name: "masque", Interface: "masque0", LocalUser: "masque", Policy: Policy{Default: Tunnel}}
	owner := filepath.Join(Directory, ".transport-rules")
	var script strings.Builder
	script.WriteString(`set -eu
useradd -M masque
ip link add lz-awg-out type dummy
ip link set lz-awg-out up
ip link add wan type dummy
ip link set wan up
ip -4 address add 192.0.2.1/24 dev wan
ip -6 address add 2001:db8::1/64 dev wan nodad
ip -4 rule add priority 12000 to 203.0.113.4 lookup main
iptables -t filter -A OUTPUT -m conntrack --ctstate ESTABLISHED -j ACCEPT
`)
	for _, sources := range [][]LinuxSource{{awg}, {masque}, {awg, masque}, {awg}} {
		routing, err := routingScript(sources, nil, false, sources, owner, false)
		if err != nil {
			t.Fatal(err)
		}
		script.WriteString(routing)
		script.WriteString(`for family in 4 6; do
 test "$(ip -"$family" rule show | grep -c '^10119:')" -eq 1
 test "$(ip -"$family" rule show | grep -c '^10120:')" -eq 1
done
for mark in 0x40000000 0x60000000 0x60000008; do
 ip -4 route get 192.0.2.2 mark "$mark" | grep -q 'dev wan'
 ip -6 route get 2001:db8::2 mark "$mark" | grep -q 'dev wan'
 # There is a device route in table 51823, but a missing WAN route
 # must terminate lookup before a transport packet can reach that table.
 if ip -4 route get 203.0.113.2 mark "$mark"; then exit 90; fi
 if ip -6 route get 2001:db8:1::2 mark "$mark"; then exit 91; fi
done
ip -4 route get 192.0.2.2 mark 0x20000000 | grep -q 'dev lz-awg-out'
if ip -6 route get 2001:db8::2 mark 0x20000000; then exit 92; fi
for bin in iptables ip6tables; do
 $bin -t mangle -C LZC_OUT -m mark --mark 0x40000000/0x40000000 -j RETURN
 $bin -C LZC_GUARD_OUT -m mark --mark 0x40000000/0x40000000 -o lz-awg-out -j DROP
done
`)
	}
	script.WriteString(transportRulesScript(owner))
	script.WriteString(`ip -6 rule add priority 10122 to 2001:db8::2 lookup main
if (transport_check); then exit 93; fi
transport_remove
transport_remove
ip -6 rule show | grep '^10122:' | grep -q 'lookup main'
ip -4 rule show | grep '^12000:' | grep -q 'lookup main'
iptables -C OUTPUT -m conntrack --ctstate ESTABLISHED -j ACCEPT
ip -4 rule add priority 10119 fwmark 0x40000000/0x40000000 lookup main
if (transport_check); then exit 94; fi
transport_remove
ip -4 rule show | grep -q '^10119:'
ip -4 rule del priority 10119
ip -4 rule add priority 10119 fwmark 0x40000000/0x40000000 lookup main protocol 242
if (transport_check); then exit 95; fi
transport_remove
ip -4 rule show | grep -q '^10119:'
`)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--cap-add", "NET_ADMIN", "--entrypoint", "sh", "-i", image, "-s")
	cmd.Stdin = strings.NewReader(script.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("transport policy: %v\n%s", err, out)
	}
}

func TestLinuxCascadeTrafficDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_CASCADE_DOCKER_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_CASCADE_DOCKER_IMAGE to an Amnezia development image")
	}
	policy := Policy{Default: Tunnel, Rules: []Rule{{Kind: Country, Values: []string{"NL"}, Action: Direct}}}
	routing, err := LinuxRoutingScript([]LinuxSource{
		{Name: "amnezia", Interface: "awg0", Policy: policy},
		{Name: "masque", Interface: "masque0", LocalUser: "masque", Policy: policy},
	}, CountryPrefixes{"NL": {netip.MustParsePrefix("192.0.2.2/32")}}, false)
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
ip -6 addr add 2001:db8:20::1/64 dev wan nodad
ip link set wan up
ip -n exit addr add 192.0.2.2/24 dev wan-b
ip -n exit -6 addr add 2001:db8:20::2/64 dev wan-b nodad
ip -n exit link set wan-b up
ip -n exit link set lo up
ip -n exit addr add 198.51.100.10/32 dev lo
ip -n exit route add 10.8.1.0/24 via 192.0.2.1
ip route add 198.51.100.10/32 via 192.0.2.2
ip link add clientwire type veth peer name client0
ip link set client0 netns client
ip addr add 10.77.1.1/30 dev clientwire
ip link set clientwire up
ip -n client addr add 10.77.1.2/30 dev client0
ip -n client link set client0 up
ip -n client link set lo up
umask 077
awg genkey > /tmp/ingress.key
awg genkey > /tmp/client.key
ipub=$(awg pubkey < /tmp/ingress.key)
cpub=$(awg pubkey < /tmp/client.key)
amneziawg-go -f awg0 >/tmp/ingress.log 2>&1 &
ip netns exec client amneziawg-go -f awgin >/tmp/client.log 2>&1 &
for i in $(seq 1 50); do
 if ip link show awg0 >/dev/null 2>&1 && ip -n client link show awgin >/dev/null 2>&1; then break; fi
 sleep 0.1
done
ip addr add 10.8.1.1/24 dev awg0
ip link set awg0 up
ip -n client addr add 10.8.1.2/24 dev awgin
ip -n client link set awgin up
awg set awg0 private-key /tmp/ingress.key listen-port 51821 peer "$cpub" allowed-ips 10.8.1.2/32
ip netns exec client awg set awgin private-key /tmp/client.key peer "$ipub" allowed-ips 0.0.0.0/0 endpoint 10.77.1.1:51821
ip -n client route add default via 10.8.1.1 dev awgin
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
awg set lz-awg-out fwmark 0x40000000 private-key /tmp/a.key peer "$bpub" allowed-ips 0.0.0.0/0 endpoint 192.0.2.2:51820 persistent-keepalive 1
ip netns exec exit awg set wgexit private-key /tmp/b.key listen-port 51820 peer "$apub" allowed-ips 10.200.0.2/32
openssl req -x509 -newkey rsa:2048 -nodes -keyout /tmp/key.pem -out /tmp/cert.pem -subj /CN=localhost -days 1 >/dev/null 2>&1
ip netns exec exit openssl s_server -accept 28443 -cert /tmp/cert.pem -key /tmp/key.pem -www >/tmp/target.log 2>&1 &
sleep 1
`
	verify := `iptables -t mangle -A OUTPUT -p udp --dport 51820 -m mark --mark 0x40000000/0x40000000
test "$(awg show lz-awg-out fwmark)" = 0x40000000
ip netns exec client curl -ksSf --max-time 5 https://198.51.100.10:28443/ >/dev/null
su -s /bin/sh masque -c 'curl -ksSf --max-time 5 https://198.51.100.10:28443/ >/dev/null'
awg show lz-awg-out transfer | awk '{if ($2 > 0 && $3 > 0) ok=1} END {exit !ok}'
awg show awg0 transfer | awk '{if ($2 > 0 && $3 > 0) ok=1} END {exit !ok}'
iptables -t mangle -nvxL OUTPUT | awk '/dpt:51820/ {print; if ($1 > 0) ok=1} END {exit !ok}' || { echo 'No marked IPv4 Amnezia transport observed'; exit 1; }
# The same tunnel carries fresh HTTPS connections after an underlay family change.
ip netns exec exit iptables -A INPUT -i wan-b -p udp --dport 51820 -j DROP
ip netns exec exit iptables -A OUTPUT -o wan-b -p udp --sport 51820 -j DROP
ip6tables -t mangle -A OUTPUT -o wan -p udp --dport 51820 -m mark --mark 0x40000000/0x40000000
awg set lz-awg-out peer "$bpub" endpoint '[2001:db8:20::2]:51820'
ip netns exec client curl -ksSf --max-time 5 https://198.51.100.10:28443/ >/dev/null
su -s /bin/sh masque -c 'curl -ksSf --max-time 5 https://198.51.100.10:28443/ >/dev/null'
ip6tables -t mangle -nvxL OUTPUT | awk '/dpt:51820/ {print; if ($1 > 0) ok=1} END {exit !ok}' || { echo 'No marked IPv6 Amnezia transport observed'; exit 1; }
ip link del lz-awg-out
if su -s /bin/sh masque -c 'curl -ksSf --max-time 2 https://198.51.100.10:28443/ >/dev/null'; then echo 'MASQUE failed open'; exit 1; fi
if ip netns exec client curl -ksSf --max-time 2 https://198.51.100.10:28443/ >/dev/null; then echo 'Amnezia failed open'; exit 1; fi
# The GeoIP direct exception and the host's default path survive tunnel loss.
ip netns exec client curl -ksSf --max-time 5 https://192.0.2.2:28443/ >/dev/null
su -s /bin/sh masque -c 'curl -ksSf --max-time 5 https://192.0.2.2:28443/ >/dev/null'
curl -ksSf --max-time 5 https://198.51.100.10:28443/ >/dev/null
`
	masqueBinary := os.Getenv("LAZGATE_CASCADE_MASQUE_BINARY")
	masqueProbe := os.Getenv("LAZGATE_CASCADE_MASQUE_PROBE")
	ufwImage := os.Getenv("LAZGATE_CASCADE_REAL_UFW_IMAGE")
	if masqueProbe != "" && (masqueBinary == "" || ufwImage == "") {
		t.Fatal("CONNECT-IP requires the MASQUE server and UFW fixture image")
	}
	if masqueBinary != "" {
		web := `hash=$(printf test-pass | /test-masque hash-password)
chmod 644 /tmp/cert.pem
install -d -o masque -g masque -m 700 /tmp/masque-run
cat > /tmp/masque.toml <<EOF
[tls]
cert_path = "/tmp/cert.pem"
key_path = "/tmp/key.pem"
[[listeners]]
listen_addr = "10.77.1.1:24445"
transport = "http2"
[listeners.auth]
enabled = true
mode = "basic"
[[listeners.auth.users]]
id = "b4309c47-55a8-5f4a-900f-821896e447a1"
username = "test"
password_hash = "$hash"
[[listeners]]
listen_addr = "10.77.1.1:24445"
transport = "http3"
[listeners.auth]
enabled = true
mode = "basic"
[[listeners.auth.users]]
id = "12774860-e9c5-412e-9de6-dbebf5e86497"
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
chgrp masque /tmp/masque.toml /tmp/key.pem
chmod 640 /tmp/masque.toml /tmp/key.pem
for proto in tcp udp; do
 iptables -t raw -A PREROUTING -i clientwire -p "$proto" --dport 24445 -j CT --notrack
 iptables -t raw -A OUTPUT -o clientwire -p "$proto" --sport 24445 -j CT --notrack
 iptables -t mangle -A OUTPUT -o clientwire -p "$proto" --sport 24445 -m mark --mark 0x40000000/0x40000000
done
`
		launch := "/test-masque --transport-socket-mark 1073741824 -c /tmp/masque.toml --status-socket /tmp/masque-run/status.sock"
		if masqueProbe != "" {
			web = strings.Replace(web, "[ip_proxy]\nenabled = false", cascadeConnectIPConfig, 1)
			web = strings.Replace(web, "[udp_proxy]\nenabled = false", "[udp_proxy]\nenabled = true\nallow_targets = [\"198.51.100.10/32\", \"192.0.2.2/32\"]\ndeny_targets = []", 1)
			web += "systemd-run --quiet --unit=fixture-masque --property=User=masque --property=AmbientCapabilities=CAP_NET_ADMIN " + launch + "\n"
			web += cascadeConnectIPSetup
			verify = strings.Replace(verify, "ip link del lz-awg-out", cascadeConnectIPVerify, 1)
		} else {
			web += "install -m 755 /test-masque /tmp/marked-masque\nsetcap cap_net_raw+ep /tmp/marked-masque\n"
			web += "su -s /bin/sh masque -c '" + strings.Replace(launch, "/test-masque", "/tmp/marked-masque", 1) + "' >/tmp/masque.log 2>&1 &\nsleep 1\n"
		}
		setup += web
		probe := "ip netns exec client curl -ksSf --max-time 5 --proxy-insecure --proxy-http2 -x https://10.77.1.1:24445 --proxy-user test:test-pass https://198.51.100.10:28443/ >/dev/null"
		direct := strings.Replace(probe, "198.51.100.10", "192.0.2.2", 1)
		verify = strings.Replace(verify, "ip link del lz-awg-out", probe+" || { cat /tmp/masque.log 2>/dev/null || journalctl -u fixture-masque --no-pager; exit 1; }\n"+
			"iptables -t mangle -nvxL OUTPUT | awk '/spt:24445/ && $1 > 0 {ok=1} END {exit !ok}'\nip link del lz-awg-out\nif "+probe+"; then echo 'MASQUE CONNECT failed open'; exit 1; fi\n"+direct, 1)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var mounts []string
	if masqueBinary != "" {
		mounts = append(mounts, "-v", masqueBinary+":/test-masque:ro")
	}
	if masqueProbe != "" {
		mounts = append(mounts, "-v", masqueProbe+":/test-masque-probe:ro")
	}
	args := []string{"run", "--rm", "--network", "none", "--privileged", "--entrypoint", "sh", "-i"}
	args = append(append(args, mounts...), image, "-s")
	if ufwImage != "" {
		archive, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--entrypoint", "tar", image,
			"-C", "/usr/local/bin", "-cf", "-", "awg", "amneziawg-go").Output()
		if err != nil {
			t.Fatal(err)
		}
		toolsArchive := filepath.Join(t.TempDir(), "awg.tar")
		if err := os.WriteFile(toolsArchive, archive, 0600); err != nil {
			t.Fatal(err)
		}
		mounts = append(mounts, "-v", toolsArchive+":/awg.tar:ro")
		run := []string{"run", "--rm", "-d", "--privileged", "--cgroupns=private",
			"--tmpfs", "/run", "--tmpfs", "/run/lock", "--entrypoint", "/sbin/init"}
		raw, err := exec.CommandContext(ctx, "docker", append(append(run, mounts...), ufwImage)...).CombinedOutput()
		if err != nil {
			t.Fatalf("disposable fixture: %v\n%s", err, raw)
		}
		id := strings.TrimSpace(string(raw))
		t.Cleanup(func() {
			cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = exec.CommandContext(cleanup, "docker", "stop", id).Run()
		})
		args = []string{"exec", "-i", id, "/bin/sh", "-s"}
		setup = `set -eu
for i in $(seq 1 50); do
 test ! -S /run/systemd/private || break
 sleep 0.1
done
state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) echo "Fixture systemd is $state" >&2; exit 1 ;; esac
apt-get update -qq
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw nftables iproute2 ipset curl openssl python3 >/tmp/cascade-packages.log 2>&1 || { cat /tmp/cascade-packages.log; exit 1; }
tar -xf /awg.tar -C /usr/local/bin
umask 077
ufw default deny incoming
ufw default deny routed
ufw allow in on clientwire from 10.77.1.2 to 10.77.1.1 port 51821 proto udp
ufw allow in on clientwire from 10.77.1.2 to 10.77.1.1 port 24445 proto tcp
ufw allow in on clientwire from 10.77.1.2 to 10.77.1.1 port 24445 proto udp
ufw route allow in on awg0 out on lz-awg-out from 10.8.1.0/24 to 198.51.100.10 port 28443 proto tcp
ufw route allow in on awg0 out on wan from 10.8.1.0/24 to 192.0.2.2 port 28443 proto tcp
ufw route allow in on masque0 out on lz-awg-out from 10.89.0.0/24 to 198.51.100.10 port 28444 proto udp
ufw route allow in on masque0 out on wan from 10.89.0.0/24 to 192.0.2.2 port 28444 proto udp
ufw --force enable
ufw version
iptables --version
umask 022
` + setup
		if masqueProbe == "" {
			verify = strings.Replace(verify, "ip link del lz-awg-out", "ufw reload\nip link del lz-awg-out\nufw reload", 1)
		}
	}
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Stdin = strings.NewReader(setup + routing + verify)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cascade traffic: %v\n%s", err, out)
	} else {
		t.Logf("%s", out)
	}
}

const cascadeConnectIPConfig = `[ip_proxy]
enabled = true
require_tun = true
tun_name = "masque0"
ipv4_pool = "10.89.0.0/24"
allow_targets = ["198.51.100.10/32", "192.0.2.2/32"]
deny_targets = []`

const cascadeConnectIPSetup = `for i in $(seq 1 50); do
 if ip link show masque0 >/dev/null 2>&1; then break; fi
 sleep 0.1
done
if ! ip route replace 10.89.0.0/24 dev masque0; then journalctl -u fixture-masque --no-pager; exit 1; fi
ip netns exec exit python3 -u -c 'import select, socket
listeners = []
for addr in ("198.51.100.10", "192.0.2.2"):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.bind((addr, 28444))
    listeners.append(s)
while True:
    for s in select.select(listeners, [], [])[0]:
        data, peer = s.recvfrom(4096)
        print(peer[0], flush=True)
        s.sendto(data, peer)
' >/tmp/fixture-ip-peers &
iptables -t nat -A POSTROUTING -s 10.89.0.0/24 -o wan -j MASQUERADE
sleep 1
probe_connect_udp() {
 printf 'test-pass\n' | ip netns exec client timeout 12 /test-masque-probe fixture:24445 --transport http3 --resolve 10.77.1.1 --insecure --username test --password-stdin --skip-tcp --udp-target "$1:28444" --udp-mode echo
}
probe_connect_ip() {
 printf 'test-pass\n' | ip netns exec client timeout 12 /test-masque-probe fixture:24445 --transport "${2:-http2}" --resolve 10.77.1.1 --insecure --username test --password-stdin --skip-tcp --skip-udp --connect-ip --ip-target "$1:28444" --ip-mode echo
}
`

const cascadeConnectIPVerify = `probe_connect_udp 198.51.100.10
iptables -t mangle -nvxL OUTPUT | awk '/udp spt:24445/ && $1 > 0 {ok=1} END {exit !ok}'
probe_connect_ip 198.51.100.10
probe_connect_ip 198.51.100.10 http3
grep -Fxq 10.200.0.2 /tmp/fixture-ip-peers
ufw reload
probe_connect_ip 198.51.100.10
ip link del lz-awg-out
ufw reload
before=$(wc -l </tmp/fixture-ip-peers)
if probe_connect_udp 198.51.100.10; then echo 'CONNECT-UDP failed open'; exit 1; fi
if probe_connect_ip 198.51.100.10; then echo 'CONNECT-IP failed open'; exit 1; fi
test "$before" -eq "$(wc -l </tmp/fixture-ip-peers)"
probe_connect_ip 192.0.2.2
probe_connect_udp 192.0.2.2
grep -Fxq 192.0.2.1 /tmp/fixture-ip-peers
`
