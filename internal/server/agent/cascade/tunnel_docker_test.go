package cascade

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
)

func TestRelatedCascadeWatchdogDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_UFW_SYSTEMD_TEST_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_UFW_SYSTEMD_TEST_IMAGE to a disposable systemd image")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "docker", "run", "--rm", "-d", "--privileged", "--cgroupns=private",
		"--tmpfs", "/run", "--tmpfs", "/run/lock", "--entrypoint", "/sbin/init", image).Output()
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(string(raw))
	t.Cleanup(func() { _ = exec.Command("docker", "stop", "-t", "5", id).Run() })
	job := operations.CascadeUpdate{OperationID: util.New(), UpdateTunnel: true, UpdateRouting: true}
	const setup = `set -eu
for i in $(seq 1 50); do
 if test -S /run/systemd/private; then break; fi
 sleep 0.1
done
state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) exit 1 ;; esac
install -d /etc/hysteria
printf '%s\n' 'previous VPN routing' >/etc/hysteria/config.yaml
printf '%s\n' 'previous tunnel peer' >/etc/hysteria/lazgate-cascade-client.yaml
printf '[Service]\nExecStart=/bin/sleep infinity\n' >/etc/systemd/system/hysteria-server.service
systemctl daemon-reload
systemctl start hysteria-server
`
	restore := base64.StdEncoding.EncodeToString([]byte(restoreScript(job, true)))
	body := setup + backupScript(job, true) + uninstall.PrepareScript(uninstall.Cascade) +
		"printf '%s' " + provisioning.ShellQuote(restore) + " | base64 -d | " + cascadeSettingsCommand(job, "arm") + "\n" +
		"unit=lazgate-settings-cascade-" + job.OperationID.String() + "\n" +
		`systemctl is-enabled --quiet "$unit.timer"
systemctl is-active --quiet "$unit.timer"
printf '%s\n' 'draft VPN routing' >/etc/hysteria/config.yaml
printf '%s\n' 'draft tunnel peer' >/etc/hysteria/lazgate-cascade-client.yaml
override="/etc/systemd/system/$unit.timer.d"
install -d "$override"
printf '[Timer]\nOnCalendar=\nOnActiveSec=1s\n' >"$override/fixture.conf"
systemctl daemon-reload
systemctl restart "$unit.timer"
for i in $(seq 1 50); do
 if test -f "$backup/restored"; then break; fi
 sleep 0.2
done
grep -Fx 'previous VPN routing' /etc/hysteria/config.yaml
grep -Fx 'previous tunnel peer' /etc/hysteria/lazgate-cascade-client.yaml
systemctl is-active --quiet hysteria-server
` + cascadeSettingsCommand(job, "check") + " | grep -Fx 'LAZGATE_SETTINGS rolled-back'\n"
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", id, "/bin/bash", "-s")
	cmd.Stdin = strings.NewReader(body)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("local cascade watchdog: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
}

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
FwMark = off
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
sed -i "s/$bpub/$cpub/;s/51820/51821/;s/10.200.0.2/10.200.0.3/;s/1400/1380/;s/FwMark = off/FwMark = 0x40000000/" /etc/amnezia/amneziawg/lz-awg-out.conf
`
	// Public keys may contain '/', so use a delimiter absent from base64.
	change = strings.Replace(change, `s/$bpub/$cpub/`, `s|$bpub|$cpub|`, 1)
	restore := `ip netns exec exit awg set wgexit private-key /tmp/b.key listen-port 51820
cp /tmp/old.conf /etc/amnezia/amneziawg/lz-awg-out.conf
`
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--privileged", "--entrypoint", "sh", "-i", image, "-s")
	cmd.Stdin = strings.NewReader(setup + syncTunnelScript + check + change + syncTunnelScript + check + "ip -o addr show dev lz-awg-out | grep -q '10.200.0.3/32'\nip -o link show dev lz-awg-out | grep -q 'mtu 1380'\n" + "test \"$(awg show lz-awg-out fwmark)\" = 0x40000000\n" + restore + syncTunnelScript + check + "test \"$(awg show lz-awg-out fwmark)\" = off\n")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("tunnel replacement: %v\n%s", err, out)
	}
}

func TestFirstCascadeRollbackRemovesGuardsBeforeTransportMarkerDocker(t *testing.T) {
	image, binary := os.Getenv("LAZGATE_CASCADE_DOCKER_IMAGE"), os.Getenv("LAZGATE_CASCADE_BINARY")
	if image == "" || binary == "" {
		t.Skip("set LAZGATE_CASCADE_DOCKER_IMAGE and LAZGATE_CASCADE_BINARY")
	}

	job := operations.CascadeUpdate{OperationID: util.New(), UpdateTunnel: true, UpdateRouting: true}
	const setup = `set -eu
umask 077
install -d /tmp/fixture-bin /etc/lazgate-amnezia-agent /etc/amnezia/amneziawg
install -m 755 /cascade-build /usr/local/bin/lazgate-cascade-utils
cat >/tmp/fixture-bin/awg <<'SH'
#!/bin/sh
test "$*" = 'show lz-awg-out fwmark'
echo 0x40000000
SH
cat >/tmp/fixture-bin/systemctl <<'SH'
#!/bin/sh
case "$*" in
 'is-active --quiet awg-quick@awg0') exit 0 ;;
 'is-active --quiet '*) exit 3 ;;
 'start awg-quick@awg0') touch /tmp/source-resumed ;;
esac
SH
chmod 755 /tmp/fixture-bin/awg /tmp/fixture-bin/systemctl
export PATH=/tmp/fixture-bin:$PATH
exec 7>/run/lazgate-host.lock
flock -x 7
for family in 4 6; do
 ip -"$family" rule add priority 10119 fwmark 0x8 lookup main
 ip -"$family" rule add priority 10123 fwmark 0x20000000/0x20000000 lookup 51823
 ip -"$family" rule show >"/tmp/policy-before-$family"
done
for bin in iptables ip6tables; do
 "$bin" -A OUTPUT -o lo -j ACCEPT
 "$bin" -S >/tmp/"$bin"-before
done
`
	const failApply = `cat >/etc/lazgate-amnezia-agent/cascade-routing.json <<'JSON'
{"version":1,"source":{"name":"amnezia","interface":"awg0","policy":{"default":"tunnel"}},"outgoing_ipv6":false}
JSON
ln -s /etc/lazgate-amnezia-agent/cascade-routing.json /etc/lazgate-cascade/awg0.conf
touch /etc/amnezia/amneziawg/lz-awg-out.conf
if /usr/local/bin/lazgate-cascade-utils --lock-fd 9 update >/tmp/apply.log 2>&1; then
 echo 'first apply unexpectedly succeeded' >&2
 exit 1
fi
grep -F 'foreign policy rule conflicts' /tmp/apply.log
grep -F 'traffic remains blocked' /tmp/apply.log
test ! -e /etc/lazgate-cascade/conf.json
test ! -e /etc/lazgate-cascade/.transport-rules
for bin in iptables ip6tables; do
 "$bin" -C FORWARD -j LZC_GUARD_IN
 "$bin" -C OUTPUT -j LZC_GUARD_OUT
 "$bin" -C LZC_GUARD_IN -i awg0 -j DROP
done
flock -u 9
`
	const verify = `for bin in iptables ip6tables; do
 "$bin" -S | diff -u /tmp/"$bin"-before -
done
for family in 4 6; do
 ip -"$family" rule show | diff -u "/tmp/policy-before-$family" -
done
test -f "$backup/restored"
test -f /tmp/source-resumed
test ! -e /etc/lazgate-cascade/.transport-rules
test ! -e /etc/lazgate-cascade/conf.json
test ! -L /etc/lazgate-cascade/awg0.conf
test ! -e /etc/lazgate-amnezia-agent/cascade-routing.json
test ! -e /etc/amnezia/amneziawg/lz-awg-out.conf
`
	const retry = `# Simulate a retry after cleanup completed but the receipt was lost.
unlink "$backup/restored"
flock -x 7
`
	restore := "(\n" + restoreScript(job, false) + ")\n"
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--cap-add", "NET_ADMIN",
		"--entrypoint", "sh", "-i", "-v", binary+":/cascade-build:ro", image, "-s")
	cmd.Stdin = strings.NewReader(setup + backupScript(job, false) + failApply + restore + verify + retry + restore + verify)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("first cascade rollback: %v\n%s", err, out)
	}
}
