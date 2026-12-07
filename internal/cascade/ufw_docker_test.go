package cascade

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestCascadeDoesNotLeakDuringUFWReloadDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_UFW_SYSTEMD_TEST_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_UFW_SYSTEMD_TEST_IMAGE to a disposable Ubuntu systemd image")
	}
	routing, err := LinuxRoutingScript([]LinuxSource{
		{Name: "amnezia", Interface: "awg0", Policy: Policy{Default: Tunnel}},
		{Name: "masque", LocalUser: "masque", Policy: Policy{Default: Tunnel}},
	}, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "docker", "run", "--rm", "-d", "--privileged",
		"--cgroupns=private", "--tmpfs", "/run", "--tmpfs", "/run/lock", "--entrypoint", "/sbin/init", image).CombinedOutput()
	if err != nil {
		t.Fatalf("disposable fixture: %v\n%s", err, raw)
	}
	id := strings.TrimSpace(string(raw))
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = exec.CommandContext(cleanup, "docker", "stop", id).Run()
	})
	const setup = `set -eu
for attempt in $(seq 1 50); do
    test ! -S /run/systemd/private || break
    sleep 0.1
done
state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) echo "Fixture systemd is $state" >&2; exit 1 ;; esac
apt-get update -qq >/tmp/apt-ufw.log 2>&1 || { cat /tmp/apt-ufw.log; exit 1; }
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw nftables iproute2 ipset >>/tmp/apt-ufw.log 2>&1 || { cat /tmp/apt-ufw.log; exit 1; }
ufw version
iptables --version
id masque >/dev/null 2>&1 || useradd -M masque
ip netns add client
ip netns add observer
ip link add fw-wan type veth peer name observer0
ip link set observer0 netns observer
ip addr add 198.51.100.1/24 dev fw-wan
ip link set fw-wan up
ip -n observer addr add 198.51.100.2/24 dev observer0
ip -n observer link set observer0 up
ip link add awg0 type veth peer name client0
ip link set client0 netns client
ip addr add 192.0.2.1/24 dev awg0
ip link set awg0 up
ip -n client addr add 192.0.2.2/24 dev client0
ip -n client link set client0 up
ip -n client route add default via 192.0.2.1
ip link add lz-awg-out type dummy
ip link set lz-awg-out up
sysctl -qw net.ipv4.ip_forward=1
ufw default deny routed
# The WAN path is deliberately available to valid packets so the test
# detects loss of cascade isolation even with a permissive foreign route.
ufw route allow in on awg0 out on fw-wan from 192.0.2.0/24 to 198.51.100.2 port 28443 proto udp
ufw --force enable
cat >/tmp/observe-egress.py <<'PY'
import socket
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
s.bind(('198.51.100.2', 28443))
print('ready', flush=True)
while True:
    payload, source = s.recvfrom(1024)
    print(payload.decode(), source[0], flush=True)
PY
cat >/tmp/send-egress.py <<'PY'
import socket
import sys
import time
s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
if len(sys.argv) > 3:
    s.setsockopt(socket.SOL_SOCKET, socket.SO_MARK, int(sys.argv[3], 0))
for _ in range(int(sys.argv[2])):
    try:
        s.sendto(sys.argv[1].encode(), ('198.51.100.2', 28443))
    except OSError:
        pass
    time.sleep(.005)
PY
ip netns exec observer python3 /tmp/observe-egress.py >/tmp/cascade-wire.log &
for i in $(seq 1 50); do
 if grep -q '^ready$' /tmp/cascade-wire.log; then break; fi
 sleep .1
done
ip netns exec client python3 /tmp/send-egress.py baseline-awg 3
runuser -u masque -- python3 /tmp/send-egress.py baseline-masque 3
for i in $(seq 1 50); do
 if grep -q '^baseline-awg ' /tmp/cascade-wire.log && grep -q '^baseline-masque ' /tmp/cascade-wire.log; then break; fi
 sleep .1
done
grep '^baseline-awg ' /tmp/cascade-wire.log
grep '^baseline-masque ' /tmp/cascade-wire.log
`
	const concurrent = `set -eu
# Exercise a real masque-owned socket without a conntrack entry and with both bits.
marked_transport() {
 systemd-run --quiet --wait --collect --property=User=masque --property=AmbientCapabilities=CAP_NET_RAW \
  /usr/bin/python3 /tmp/send-egress.py "$1" 3 0x60000000
}
iptables -w 10 -t raw -A OUTPUT -o fw-wan -p udp --dport 28443 -j CT --notrack
marked_transport transport-before
grep -q '^transport-before ' /tmp/cascade-wire.log
# A main-table route back into the tunnel must hit the permanent transport guard.
ip route add 198.51.100.2/32 dev lz-awg-out
marked_transport transport-wrong-device
iptables -w 10 -nvxL LZC_GUARD_OUT | awk '$3 == "DROP" && $1 > 0 { ok=1 } END { exit !ok }'
ip route del 198.51.100.2/32 dev lz-awg-out
ip netns exec client python3 /tmp/send-egress.py leak-awg 2500 &
a=$!
runuser -u masque -- python3 /tmp/send-egress.py leak-masque 2500 &
b=$!
kill -0 "$a"
kill -0 "$b"
ufw reload &
reload=$!
ip link del lz-awg-out
wait "$reload"
for i in 1 2 3; do
 kill -0 "$a"
 kill -0 "$b"
 ufw reload
done
python3 /tmp/send-egress.py control 3
marked_transport transport-after
wait "$a" "$b"
grep '^control ' /tmp/cascade-wire.log
grep '^transport-after ' /tmp/cascade-wire.log
if grep -E '^(leak-(awg|masque)|transport-wrong-device) ' /tmp/cascade-wire.log; then
 echo 'Cascade traffic escaped to the direct WAN while UFW was reloading' >&2
 exit 1
fi
`
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", id, "/bin/sh", "-s")
	cmd.Stdin = strings.NewReader(setup + routing + concurrent)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cascade during UFW reload: %v\n%s", err, out)
	} else {
		t.Logf("%s", out)
	}
}
