package firewall

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"laz/internal/common/util"
)

func TestUFWRestrictedSSHDocker(t *testing.T) {
	if os.Getenv("LAZGATE_UFW_DOCKER_TEST") != "1" {
		t.Skip("set LAZGATE_UFW_DOCKER_TEST=1 to run disposable SSH and firewall namespaces")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	flow := Flow{Family: IPv4, Direction: Incoming, Transport: UDP, Port: 8443}
	marker := util.New()
	const fixture = `set -eu
apt-get update -qq >&2
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw iproute2 openssh-server >&2
ip netns add client
ip link add server0 type veth peer name client0 netns client
ip addr add 192.0.2.1/24 dev server0
ip -6 addr add 2001:db8:18::1/64 dev server0 nodad
ip link set server0 up
ip netns exec client ip link set lo up
ip netns exec client ip addr add 192.0.2.2/24 dev client0
ip netns exec client ip addr add 192.0.2.3/24 dev client0
ip netns exec client ip -6 addr add 2001:db8:18::2/64 dev client0 nodad
ip netns exec client ip -6 addr add 2001:db8:18::3/64 dev client0 nodad
ip netns exec client ip link set client0 up
mkdir -p /run/sshd
ssh-keygen -q -t ed25519 -N '' -f /tmp/management
ssh-keygen -q -t ed25519 -N '' -f /tmp/hostkey
chmod 600 /tmp/management.pub
printf '[192.0.2.1]:2222 %s\n' "$(cat /tmp/hostkey.pub)" >/tmp/known_hosts
printf '[2001:db8:18::1]:2202 %s\n' "$(cat /tmp/hostkey.pub)" >>/tmp/known_hosts
/usr/sbin/sshd -f /dev/null -h /tmp/hostkey \
 -o ListenAddress=192.0.2.1:2222 -o 'ListenAddress=[2001:db8:18::1]:2202' -o PermitRootLogin=prohibit-password \
 -o AuthorizedKeysFile=/tmp/management.pub -o StrictModes=no
probe() {
 case "$1" in
  *:*) host=2001:db8:18::1; port=2202 ;;
  *) host=192.0.2.1; port=2222 ;;
 esac
 ip netns exec client ssh -F /dev/null -n -b "$1" -p "$port" \
  -o BatchMode=yes -o ConnectTimeout=2 -o ControlMaster=no \
  -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/tmp/known_hosts \
  -o GlobalKnownHostsFile=/dev/null -i /tmp/management "root@$host" 'echo authenticated'
}
interrupt_reload() {
    rm -f /tmp/reload-completed
    ip netns exec client ssh -F /dev/null -n -b 192.0.2.2 -p 2222 \
      -o BatchMode=yes -o ConnectTimeout=2 -o ControlMaster=no \
      -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/tmp/known_hosts \
      -o GlobalKnownHostsFile=/dev/null -i /tmp/management root@192.0.2.1 \
      'setsid sh -c "ufw reload >/tmp/detached-reload.log 2>&1 && touch /tmp/reload-completed" </dev/null >/dev/null 2>&1 & kill -KILL "$PPID"'
}
check_management() {
 test "$(probe 192.0.2.2)" = authenticated
 test "$(probe 2001:db8:18::2)" = authenticated
}
check_rejected_sources() {
 for source in 192.0.2.3 2001:db8:18::3; do
  if probe "$source"; then echo "unapproved SSH source $source was accepted" >&2; exit 1; fi
 done
}
test "$(probe 192.0.2.3)" = authenticated
test "$(probe 2001:db8:18::3)" = authenticated
ufw default deny incoming
ufw allow in on server0 proto tcp from 192.0.2.2 to 192.0.2.1 port 2222
ufw allow in on server0 proto tcp from 2001:db8:18::2 to 2001:db8:18::1 port 2202
ufw --force enable
check_management
check_rejected_sources
`
	scenario := fixtureUFWChange(t, flow, marker, false, "") + `check_management
if interrupt_reload; then echo 'fixture SSH did not disconnect' >&2; exit 1; fi
for attempt in $(seq 1 50); do
    test ! -f /tmp/reload-completed || break
    sleep 0.1
done
test -f /tmp/reload-completed || { cat /tmp/detached-reload.log >&2; exit 1; }
check_management
` + fixtureUFWChange(t, flow, marker, true, "") + `check_management
check_rejected_sources
iptables -C ufw-user-input -i server0 -s 192.0.2.2/32 -d 192.0.2.1/32 -p tcp --dport 2222 -j ACCEPT
ip6tables -C ufw6-user-input -i server0 -s 2001:db8:18::2/128 -d 2001:db8:18::1/128 -p tcp --dport 2202 -j ACCEPT
`
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "-i", "--privileged", "--hostname", "lazgate-ufw-ssh-test", "debian:bookworm-slim", "sh", "-s")
	cmd.Stdin = strings.NewReader(fixture + scenario)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("disposable SSH/firewall test: %v\n%s", err, output)
	}
}
