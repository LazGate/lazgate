package cascade

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestTunnelReplacementPreservesRoutingDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_CASCADE_DOCKER_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_CASCADE_DOCKER_IMAGE to run the isolated tunnel test")
	}
	setup := `set -eu
umask 077
mkdir -p /dev/net /etc/amnezia/amneziawg /tmp/bin
test -e /dev/net/tun || mknod /dev/net/tun c 10 200
printf '#!/bin/sh\nexit 0\n' >/tmp/bin/systemctl
chmod +x /tmp/bin/systemctl
export PATH=/tmp/bin:$PATH
ip netns add exit
ip link add wan type veth peer name wan-b
ip link set wan-b netns exit
ip addr add 192.0.2.1/24 dev wan
ip link set wan up
ip -n exit addr add 192.0.2.2/24 dev wan-b
ip -n exit link set wan-b up
ip -n exit link set lo up
awg genkey >/tmp/a.key
awg genkey >/tmp/b.key
awg genkey >/tmp/c.key
apub=$(awg pubkey </tmp/a.key)
bpub=$(awg pubkey </tmp/b.key)
cpub=$(awg pubkey </tmp/c.key)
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
ip netns exec exit awg set wgexit private-key /tmp/b.key listen-port 51820 peer "$apub" allowed-ips 10.200.0.2/32,10.200.0.3/32
openssl req -x509 -newkey rsa:2048 -nodes -keyout /tmp/key.pem -out /tmp/cert.pem -subj /CN=localhost -days 1 >/dev/null 2>&1
ip netns exec exit openssl s_server -accept 28443 -cert /tmp/cert.pem -key /tmp/key.pem -www >/tmp/target.log 2>&1 &
ip rule add priority 10123 fwmark 0x20000000/0x20000000 lookup 51823
ip route add default dev lz-awg-out table 51823
iptables -t mangle -N TEST_CASCADE
iptables -t mangle -A PREROUTING -j TEST_CASCADE
iptables-save | grep -v '^#' | sed -E 's/\[[0-9]+:[0-9]+\]/[0:0]/g' >/tmp/rules.before
ip rule show >/tmp/policy.before
ip route show table 51823 >/tmp/routes.before
cat >/etc/amnezia/amneziawg/lz-awg-out.conf <<EOF
[Interface]
PrivateKey = $(cat /tmp/a.key)
Address = 10.200.0.2/32
MTU = 1400
Table = off
[Peer]
PublicKey = $bpub
AllowedIPs = 0.0.0.0/0
Endpoint = 192.0.2.2:51820
PersistentKeepalive = 1
EOF
cp /etc/amnezia/amneziawg/lz-awg-out.conf /tmp/old.conf
`
	check := `curl --interface lz-awg-out -ksSf --max-time 5 https://10.200.0.1:28443/ >/dev/null
awg show lz-awg-out latest-handshakes | awk '{if ($2>0) ok=1} END {exit !ok}'
iptables-save | grep -v '^#' | sed -E 's/\[[0-9]+:[0-9]+\]/[0:0]/g' >/tmp/rules.after
ip rule show >/tmp/policy.after
ip route show table 51823 >/tmp/routes.after
cmp /tmp/rules.before /tmp/rules.after
cmp /tmp/policy.before /tmp/policy.after
cmp /tmp/routes.before /tmp/routes.after
`
	change := `ip netns exec exit awg set wgexit private-key /tmp/c.key listen-port 51821
sed -i "s/$bpub/$cpub/;s/51820/51821/;s/10.200.0.2/10.200.0.3/;s/1400/1380/" /etc/amnezia/amneziawg/lz-awg-out.conf
`
	// Public keys may contain '/', so use a delimiter absent from base64.
	change = strings.Replace(change, `s/$bpub/$cpub/`, `s|$bpub|$cpub|`, 1)
	restore := `ip netns exec exit awg set wgexit private-key /tmp/b.key listen-port 51820
cp /tmp/old.conf /etc/amnezia/amneziawg/lz-awg-out.conf
`
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--privileged", "--entrypoint", "sh", "-i", image, "-s")
	cmd.Stdin = strings.NewReader(setup + syncTunnelScript + check + change + syncTunnelScript + check + "ip -o addr show dev lz-awg-out | grep -q '10.200.0.3/32'\nip -o link show dev lz-awg-out | grep -q 'mtu 1380'\n" + restore + syncTunnelScript + check)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("tunnel replacement: %v\n%s", err, out)
	}
}
