package cascade

import (
	"context"
	"encoding/base64"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	domain "laz/internal/common/protocol/cascade"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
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
	body := setup + backupScript(job, true) + uninstall.PrepareScript(recoveryComponent(true)) +
		"printf '%s' " + util.ShellQuote(restore) + " | base64 -d | " + cascadeSettingsCommand(job, "arm", true) + "\n" +
		"unit=lazgate-settings-cascade-" + job.OperationID.String() + "\n" +
		`test ! -e /var/lib/lazgate/uninstallers/cascade
systemctl cat "$unit.service" | grep -q '/uninstallers/hysteria/'
systemctl is-enabled --quiet "$unit.timer"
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
` + cascadeSettingsCommand(job, "check", true) + " | grep -Fx 'LAZGATE_SETTINGS rolled-back'\n"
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
	cmd.Stdin = strings.NewReader(setup + backupScript(job, false) + "test ! -d /etc/lazgate-cascade\n" + cascadeLock + failApply + restore + verify + retry + restore + verify)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("first cascade rollback: %v\n%s", err, out)
	}
}

func TestCascadeMTULifecycleDocker(t *testing.T) {
	image, binary := os.Getenv("LAZGATE_CASCADE_DOCKER_IMAGE"), os.Getenv("LAZGATE_CASCADE_BINARY")
	if image == "" || binary == "" {
		t.Skip("set LAZGATE_CASCADE_DOCKER_IMAGE and LAZGATE_CASCADE_BINARY")
	}
	hostProcedure, err := uninstall.Script(uninstall.Cascade)
	if err != nil {
		t.Fatal(err)
	}
	setup := `set -eu
umask 077
install -d /dev/net /tmp/bin /etc/amnezia/amneziawg /etc/lazgate-cascade /etc/lazgate-amnezia-agent /etc/lazgate-masque-agent
test -e /dev/net/tun || mknod /dev/net/tun c 10 200
install -m 755 /cascade-build /usr/local/bin/lazgate-cascade-utils
mkdir -p /etc/systemd/system/laz-masque.service.d
` + writeFile(domain.MasqueCascadeDropIn, domain.MasqueTransportUnit) + `
printf '#!/bin/sh\nexit 0\n' >/usr/local/bin/laz-masque-server
chmod 755 /usr/local/bin/laz-masque-server
cat >/tmp/bin/systemctl <<'SH'
#!/bin/sh
case "$*" in
 'is-active '*) exit 3 ;;
 'show firewalld.service -p ActiveState --value') echo inactive ;;
 'show -p LoadState --value '*) echo not-found ;;
esac
SH
chmod 755 /tmp/bin/systemctl
export PATH=/tmp/bin:$PATH
if command -v ufw >/dev/null; then
 ufw default deny incoming
 ufw default deny routed
 ufw --force enable
 ufw status | grep '^Status: active$'
fi
useradd -M masque
ip link add wan type dummy
ip link set wan up
ip addr add 192.0.2.1/24 dev wan
ip addr add 2001:db8:1::1/64 dev wan nodad
ip route add 198.51.100.10/32 via 192.0.2.2 mtu 1420
ip -6 route add 2001:db8:20::2/128 via 2001:db8:1::2 mtu 1450
awg genkey >/tmp/a.key
awg genkey | awg pubkey >/tmp/b.pub
peer=$(cat /tmp/b.pub)
amneziawg-go -f lz-awg-out >/tmp/awg.log 2>&1 &
for i in $(seq 1 50); do
 if ip link show lz-awg-out >/dev/null 2>&1; then break; fi
 sleep .1
done
conf=/etc/amnezia/amneziawg/lz-awg-out.conf
cat >"$conf" <<CONF
[Interface]
MTU = 1400
PrivateKey = $(cat /tmp/a.key)
Address = 10.77.1.1/24
Table = off
FwMark = 0x40000000
S4 = 16
ContentPaddingAddition = 3-16
[Peer]
PublicKey = $peer
AllowedIPs = 0.0.0.0/0, ::/0
Endpoint = 198.51.100.10:51820
CONF
awg-quick strip "$conf" >/tmp/awg.stripped
awg setconf lz-awg-out /tmp/awg.stripped
ip addr add 10.77.1.1/24 dev lz-awg-out
ip -6 addr add fd00:77::1/64 dev lz-awg-out nodad
ip link set lz-awg-out up
for bin in iptables ip6tables; do
 "$bin" -t mangle -A POSTROUTING -o lo -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --set-mss 1100
 "$bin" -t mangle -A POSTROUTING -o lz-awg-out -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu
done
cat >/etc/lazgate-amnezia-agent/cascade-routing.json <<'JSON'
{"version":1,"source":{"name":"amnezia","interface":"awg0","policy":{"default":"tunnel"}},"outgoing_ipv6":true}
JSON
cat >/etc/lazgate-masque-agent/cascade-routing.json <<'JSON'
{"version":1,"source":{"name":"masque","interface":"masque0","local_user":"masque","policy":{"default":"tunnel"}},"outgoing_ipv6":true}
JSON
ln -s /etc/lazgate-amnezia-agent/cascade-routing.json /etc/lazgate-cascade/awg0.conf
ln -s /etc/lazgate-masque-agent/cascade-routing.json /etc/lazgate-cascade/masque0.conf
util=/usr/local/bin/lazgate-cascade-utils
check_mtu() {
 test "$(cat /sys/class/net/lz-awg-out/mtu)" -eq "$1"
 grep -Fx "MTU = $1" "$conf"
 iptables -t mangle -S LZC_MSS_IN | grep -q -- "--set-mss $(($1-40))"
 ip6tables -t mangle -S LZC_MSS_IN | grep -q -- "--set-mss $(($1-60))"
}
"$util" update
"$util" verify-transport
check_mtu 1328
grep -Fx '# LazGate exit MTU = 1400' "$conf"

iptables -I INPUT -p icmp --icmp-type fragmentation-needed -j DROP
iptables -I FORWARD -p icmp --icmp-type fragmentation-needed -j DROP
ip6tables -I INPUT -p ipv6-icmp --icmpv6-type packet-too-big -j DROP
ip6tables -N FIXTURE-PMTUD
ip6tables -A FIXTURE-PMTUD -p ipv6-icmp --icmpv6-type packet-too-big -j DROP
ip6tables -I FORWARD -i lz-awg-out -j FIXTURE-PMTUD
ip6tables -I OUTPUT -o masque0 -p ipv6-icmp --icmpv6-type packet-too-big -j DROP
iptables -S >/tmp/filter4-before
ip6tables -S >/tmp/filter6-before
if "$util" verify-transport >/tmp/pmtud-check 2>&1; then
 echo "PMTUD blockers were missed" >&2
 exit 89
fi
grep 'PMTUD blocked: IPv4 fragmentation-needed .*INPUT rule 1' /tmp/pmtud-check
grep 'PMTUD blocked: IPv4 fragmentation-needed .*FORWARD rule 1' /tmp/pmtud-check
grep 'PMTUD blocked: IPv6 packet-too-big .*INPUT rule 1' /tmp/pmtud-check
grep 'PMTUD blocked: IPv6 packet-too-big .*FIXTURE-PMTUD rule 1' /tmp/pmtud-check
grep 'PMTUD blocked: IPv6 packet-too-big .*OUTPUT rule 1' /tmp/pmtud-check
iptables -S | diff -u /tmp/filter4-before -
ip6tables -S | diff -u /tmp/filter6-before -
iptables -D INPUT -p icmp --icmp-type fragmentation-needed -j DROP
iptables -D FORWARD -p icmp --icmp-type fragmentation-needed -j DROP
ip6tables -D INPUT -p ipv6-icmp --icmpv6-type packet-too-big -j DROP
ip6tables -D FORWARD -i lz-awg-out -j FIXTURE-PMTUD
ip6tables -F FIXTURE-PMTUD
ip6tables -X FIXTURE-PMTUD
ip6tables -D OUTPUT -o masque0 -p ipv6-icmp --icmpv6-type packet-too-big -j DROP
"$util" verify-transport
iptables -I INPUT -s 203.0.113.0/24 -p icmp --icmp-type fragmentation-needed -j DROP
"$util" verify-transport >/tmp/pmtud-warning 2>&1
grep 'PMTUD possible obstruction: IPv4 fragmentation-needed .*INPUT rule 1' /tmp/pmtud-warning
iptables -D INPUT -s 203.0.113.0/24 -p icmp --icmp-type fragmentation-needed -j DROP
cat >/tmp/uninstaller <<'PROCEDURE'
` + hostProcedure + `
PROCEDURE
export LAZGATE_UPDATE_ASSETS=/var/lib/lazgate/updates/fixture/assets
install -d "$LAZGATE_UPDATE_ASSETS"
printf '{}\n' >"$(dirname "$LAZGATE_UPDATE_ASSETS")/state.json"
iptables -t mangle -F LZC_MSS_IN
/bin/sh /tmp/uninstaller mtu-migrate
/bin/sh /tmp/uninstaller mtu-migrate
check_mtu 1328
restart=lazgate-cascade-restart
route_dropin=/etc/systemd/system/lazgate-cascade-routing.service.d/65-$restart.conf
awg_dropin=/etc/systemd/system/awg-quick@awg0.service.d/65-$restart.conf
masque_dropin=/etc/systemd/system/laz-masque.service.d/65-$restart.conf
test -s "$route_dropin" && test -s "$awg_dropin" && test -s "$masque_dropin"
touch /etc/systemd/system/laz-masque.service.d/90-fixture-foreign.conf

# A changed family and lower route MTU both reach the same implementation.
awg set lz-awg-out peer "$peer" endpoint '[2001:db8:20::2]:51821'
sed -i 's/^Endpoint.*/Endpoint = [2001:db8:20::2]:51821/' "$conf"
"$util" reapply
check_mtu 1338
cp "$conf" /tmp/tunnel-before
iptables -t mangle -S >/tmp/mangle-before

# Fail once after MTU has already changed and then retry with the previous rules.
ip -6 route replace 2001:db8:20::2/128 via 2001:db8:1::2 mtu 1420
real_restore=$(command -v iptables-restore)
cat >/tmp/bin/iptables-restore <<SH
#!/bin/sh
payload=\$(mktemp)
trap 'rm -f "\$payload"' EXIT
cat >"\$payload"
if grep -q '^:LZC_MSS_OUT' "\$payload" && ! test -f /tmp/failure-injected; then
 test "\$(cat /sys/class/net/lz-awg-out/mtu)" -eq 1308 || exit 98
 touch /tmp/failure-injected
 echo 'injected mangle failure' >&2
 exit 99
fi
"$real_restore" "\$@" <"\$payload"
SH
chmod 755 /tmp/bin/iptables-restore
if "$util" reapply >/tmp/failed-apply 2>&1; then exit 90; fi
grep -F 'injected mangle failure' /tmp/failed-apply
grep -F 'previous configuration restored' /tmp/failed-apply
test -f /tmp/failure-injected
cmp /tmp/tunnel-before "$conf"
iptables -t mangle -S | diff -u /tmp/mangle-before -
check_mtu 1338
if "$util" verify-transport; then exit 91; fi
"$util" reapply
check_mtu 1308

# Model a new exit setting, then replay the saved configuration after restart.
sed -i 's/^# LazGate exit MTU = .*/# LazGate exit MTU = 1290/' "$conf"
"$util" reapply
ip link set dev lz-awg-out mtu 1500
"$util" apply /etc/lazgate-cascade/conf.json
check_mtu 1290
"$util" verify-transport
ip -6 route del 2001:db8:20::2/128 via 2001:db8:1::2
if "$util" reapply; then exit 92; fi
check_mtu 1290
if ip -6 route get 2001:db8:20::2 mark 0x40000000; then exit 93; fi
ip -6 route add 2001:db8:20::2/128 via 2001:db8:1::2 mtu 1420

/bin/sh /tmp/uninstaller detach amnezia
test -f "$conf"
test ! -e "$awg_dropin" && test -s "$route_dropin" && test -s "$masque_dropin"
check_mtu 1290
if iptables -t mangle -S LZC_MSS_FWD | grep -q -- '-o awg0 '; then exit 94; fi
iptables -t mangle -S LZC_MSS_FWD | grep -q -- '-o masque0 '
/bin/sh /tmp/uninstaller detach masque
/bin/sh /tmp/uninstaller detach masque
test ! -e "$conf"
test ! -e /etc/lazgate-cascade/.transport-rules
test ! -e "$route_dropin" && test ! -e "$masque_dropin"
test -f /etc/systemd/system/laz-masque.service.d/90-fixture-foreign.conf
if ip link show lz-awg-out; then exit 95; fi
for bin in iptables ip6tables; do
 if "$bin" -t mangle -S | grep -q LZC_MSS; then exit 96; fi
 if "$bin" -t filter -S | grep -q LZC_GUARD; then exit 97; fi
 "$bin" -t mangle -C POSTROUTING -o lo -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --set-mss 1100
 "$bin" -t mangle -C POSTROUTING -o lz-awg-out -p tcp --tcp-flags SYN,RST SYN -j TCPMSS --clamp-mss-to-pmtu
done
`
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--privileged", "--entrypoint", "sh", "-i", "-v", binary+":/cascade-build:ro", image, "-s")
	cmd.Stdin = strings.NewReader(setup)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("MTU lifecycle: %v\n%s", err, out)
	} else {
		t.Logf("%s", out)
	}
}

func TestCascadeRestartsWithTunnelDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_UFW_SYSTEMD_TEST_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_UFW_SYSTEMD_TEST_IMAGE to a disposable systemd image")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "docker", "run", "--rm", "-d", "--network", "none", "--privileged", "--cgroupns=private",
		"--tmpfs", "/run", "--tmpfs", "/run/lock", "--entrypoint", "/sbin/init", image).CombinedOutput()
	if err != nil {
		t.Fatalf("start disposable systemd: %v\n%s", err, raw)
	}
	id := strings.TrimSpace(string(raw))
	t.Cleanup(func() { _ = exec.Command("docker", "stop", "-t", "5", id).Run() })
	const setup = `set -eu
for i in $(seq 1 50); do
 if test -S /run/systemd/private; then break; fi
 sleep .1
done
state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) exit 1 ;; esac
cat >/usr/local/bin/lazgate-cascade-utils <<'SH'
#!/bin/sh
set -eu
test "$*" = "apply /etc/lazgate-cascade/conf.json"
test -f /run/lz-awg-out.live
printf 'routing applied\n' >>/run/cascade-restarts
SH
chmod 755 /usr/local/bin/lazgate-cascade-utils
cat >/etc/systemd/system/awg-quick@.service <<'UNIT'
[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/bin/touch /run/%i.live
ExecStop=/usr/bin/rm -f /run/%i.live
UNIT
printf '[Service]\nExecStart=/usr/bin/sleep infinity\n' >/etc/systemd/system/laz-masque.service
`
	body := setup +
		writeFile("/etc/systemd/system/lazgate-cascade-routing.service", routingUnit) +
		writeRestartDropIn("lazgate-cascade-routing", domain.RoutingRestartDependency) +
		writeFile("/etc/systemd/system/awg-quick@awg0.service.d/60-lazgate-cascade.conf", domain.SourceDependency) +
		writeRestartDropIn("awg-quick@awg0", domain.SourceRestartDependency) +
		writeFile("/etc/systemd/system/laz-masque.service.d/60-lazgate-cascade.conf", domain.SourceDependency) +
		writeRestartDropIn("laz-masque", domain.SourceRestartDependency) + `
systemctl daemon-reload
systemctl start awg-quick@awg0
systemctl is-active --quiet awg-quick@awg0
test "$(wc -l </run/cascade-restarts)" -eq 1
systemctl restart awg-quick@lz-awg-out
for i in $(seq 1 50); do
 if test "$(wc -l </run/cascade-restarts)" -eq 2 && systemctl is-active --quiet awg-quick@awg0; then break; fi
 sleep .1
done
test "$(wc -l </run/cascade-restarts)" -eq 2
systemctl is-active --quiet awg-quick@awg0
if systemctl is-active --quiet laz-masque; then exit 90; fi
systemctl stop awg-quick@lz-awg-out
for unit in awg-quick@awg0 lazgate-cascade-routing awg-quick@lz-awg-out; do
 if systemctl is-active --quiet "$unit"; then exit 91; fi
done
systemctl start laz-masque
systemctl is-active --quiet laz-masque
test "$(wc -l </run/cascade-restarts)" -eq 3
if systemctl is-active --quiet awg-quick@awg0; then exit 92; fi
`
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", id, "/bin/sh", "-s")
	cmd.Stdin = strings.NewReader(body)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cascade restart dependencies: %v\n%s", err, out)
	}
}

func TestCascadeRegistrationDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_CASCADE_DOCKER_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_CASCADE_DOCKER_IMAGE")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	const setup = `set -eu
umask 077
# Start without the fixture image’s preinstalled utility.
rm -f /usr/local/bin/lazgate-cascade-utils
mkdir /tmp/assets
asset=lazgate-cascade-utils-linux-$(uname -m | sed 's/x86_64/amd64/;s/aarch64/arm64/')
printf '#!/bin/sh\nexit 0\n' >"/tmp/assets/$asset"
printf '{}\n' >/tmp/assets/release.json
(cd /tmp/assets; sha256sum "$asset" release.json >checksums.txt)
curl() { while test "$1" != -o; do src=$1;shift;done; cp "/tmp/assets/${src##*/}" "$2"; }
`
	install := installBinaryScript("https://example.test")
	const check = `python3 - <<'PY'
import json,pathlib,hashlib
root=pathlib.Path('/var/lib/lazgate')
r=json.loads((root/'components.json').read_text())['components']['cascade']
assert (r['origin'],r['phase'])==('lazgate','installed')
assert len(r['versions'])==1
for version,digest in r['versions'].items():
 assert hashlib.sha256((root/'uninstallers/cascade'/(version+'.sh')).read_bytes()).hexdigest()==digest
PY
`
	body := setup + "(\n" + install + cascadeLock + uninstall.FinishScript(uninstall.Cascade) + ")\n" + check + install + check
	for _, fail := range []bool{false, true} {
		script := body
		if fail {
			script = setup + "(echo corrupt > /tmp/assets/release.json)\n" + install
		}
		cmd := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--entrypoint", "sh", "-i", image, "-s")
		if fail {
			// Invoke a separate shell so that the failure test does not suppress errexit.
			script = "cat >/tmp/install <<'INSTALL'\n" + script + "\nINSTALL\nset -eu\nif sh /tmp/install; then exit 1;fi\ntest ! -e /var/lib/lazgate/uninstallers/cascade\ntest ! -e /var/lib/lazgate/components.json\ntest ! -e /usr/local/bin/lazgate-cascade-utils\n"
		}
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("download failure=%v: %v %s", fail, err, out)
		}
	}
}
