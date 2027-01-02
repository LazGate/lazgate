package uninstall

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
)

func TestUFWListenerLifecycleDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_UFW_SYSTEMD_TEST_IMAGE")
	if image == "" {
		t.Skip("set LAZGATE_UFW_SYSTEMD_TEST_IMAGE to a disposable Ubuntu systemd fixture image")
	}
	reboot := os.Getenv("LAZGATE_UFW_REBOOT_TEST") == "1"
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	id := startUFWSystemdFixture(t, ctx, image)
	procedure, err := Script(Hysteria)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := "cat >/tmp/test-ufw-procedure <<'LAZGATE_TEST_PROCEDURE'\n" + procedure + "LAZGATE_TEST_PROCEDURE\n"
	const setup = `set -eu
for attempt in $(seq 1 50); do
    test ! -S /run/systemd/private || break
    sleep 0.1
done
state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) echo "Fixture systemd is $state" >&2; exit 1 ;; esac
apt-get update -qq >/tmp/ufw-test-apt.log 2>&1 || { tail -n 40 /tmp/ufw-test-apt.log; exit 1; }
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq ufw nftables iproute2 >>/tmp/ufw-test-apt.log 2>&1 || { tail -n 40 /tmp/ufw-test-apt.log; exit 1; }
ufw allow from 192.0.2.0/29 to any port 2222 proto tcp
ufw --force enable
ufw version
iptables --version
`
	const scenario = `set -x
before=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
installation=7d673a85-aa39-4394-8909-1aa36b2e8c34
/bin/sh /tmp/test-ufw-procedure prepare /tmp/test-ufw-procedure "$installation"
procedure=/var/lib/lazgate/uninstallers/hysteria/` + string(ProcedureVersion) + `.sh
path=/var/lib/lazgate/ufw/$installation-4-8443.json
marker() { python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["marker"])' "$path"; }
/bin/sh "$procedure" ufw-open "$installation" 4 8443 "$before"
iptables -C ufw-user-input -p udp --dport 8443 -j ACCEPT
unconfirmed=$(marker)
systemctl is-active --quiet "lazgate-ufw-$unconfirmed.timer"
systemctl is-enabled --quiet "lazgate-ufw-$unconfirmed.timer"
test -f "/var/lib/lazgate/ufw-watchdogs/$unconfirmed/lazgate-ufw-$unconfirmed.service"
# An unrelated permission added after application must survive rollback.
ufw allow from 192.0.2.16/29 to any port 2224 proto tcp
systemctl start "lazgate-ufw-$unconfirmed.service" || { journalctl -u "lazgate-ufw-$unconfirmed.service" --no-pager -n 40; exit 1; }
test ! -e "$path"
if iptables -C ufw-user-input -p udp --dport 8443 -j ACCEPT 2>/dev/null; then exit 1; fi
iptables -C ufw-user-input -s 192.0.2.16/29 -p tcp --dport 2224 -j ACCEPT
ufw delete allow from 192.0.2.16/29 to any port 2224 proto tcp
test "$before" = "$(sha256sum /etc/ufw/user.rules | awk '{print $1}')"
/bin/sh "$procedure" ufw-open "$installation" 4 8443 "$before"
confirmed=$(marker)
if /bin/sh "$procedure" ufw-confirm "$installation" 4 8443 "$unconfirmed"; then exit 1; fi
/bin/sh "$procedure" ufw-confirm "$installation" 4 8443 "$confirmed"
test "$confirmed" != "$unconfirmed"
test ! -e "/etc/systemd/system/lazgate-ufw-$confirmed.timer"
/bin/sh "$procedure" ufw-rollback "$installation" 4 8443 "$confirmed"
iptables -C ufw-user-input -p udp --dport 8443 -j ACCEPT
iptables -C ufw-user-input -s 192.0.2.0/29 -p tcp --dport 2222 -j ACCEPT
new_digest=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
/bin/sh "$procedure" ufw-open "$installation" 4 9453 "$new_digest"
iptables -C ufw-user-input -p udp --dport 8443 -j ACCEPT
iptables -C ufw-user-input -p udp --dport 9453 -j ACCEPT
new_marker=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["marker"])' "/var/lib/lazgate/ufw/$installation-4-9453.json")
/bin/sh "$procedure" ufw-confirm "$installation" 4 9453 "$new_marker"
/bin/sh "$procedure" ufw-retire "$installation" 4 8443
/bin/sh "$procedure" ufw-retire "$installation" 4 8443
test ! -e "$path"
if iptables -C ufw-user-input -p udp --dport 8443 -j ACCEPT 2>/dev/null; then exit 1; fi
iptables -C ufw-user-input -p udp --dport 9453 -j ACCEPT
# A bound web listener permits only its installed destination.
scope=bind/tcp/192.0.2.5/32
digest=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
receipt=$(/bin/sh "$procedure" ufw-open "$installation" 4 8444 "$digest" "$scope" active)
bound=$(printf '%s\n' "$receipt" | sed -n 's/^LAZGATE_UFW_APPLIED //p')
test -n "$bound"
/bin/sh "$procedure" ufw-confirm "$installation" 4 8444 "$bound" "$scope"
iptables -C ufw-user-input -d 192.0.2.5/32 -p tcp --dport 8444 -j ACCEPT
if iptables -C ufw-user-input -p tcp --dport 8444 -j ACCEPT 2>/dev/null; then
    echo 'bound Hysteria rule was broadened'; exit 1
fi
ufw reload
iptables -C ufw-user-input -d 192.0.2.5/32 -p tcp --dport 8444 -j ACCEPT
enabled_digest=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
ufw disable
test "$(LC_ALL=C ufw status)" = 'Status: inactive'
test "$enabled_digest" = "$(sha256sum /etc/ufw/user.rules | awk '{print $1}')"
ufw --force enable
iptables -C ufw-user-input -d 192.0.2.5/32 -p tcp --dport 8444 -j ACCEPT
iptables -C ufw-user-input -s 192.0.2.0/29 -p tcp --dport 2222 -j ACCEPT
ufw allow from 192.0.2.8/29 to any port 2223 proto tcp
if /bin/sh "$procedure" ufw-open "$installation" 4 8445 "$enabled_digest" tcp active; then
    echo 'Stale UFW plan overwrote an external change'; exit 1
fi
stale_marker=$(python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["marker"])' "/var/lib/lazgate/ufw/$installation-4-8445-tcp.json")
/bin/sh "$procedure" ufw-rollback "$installation" 4 8445 "$stale_marker" tcp
iptables -C ufw-user-input -s 192.0.2.8/29 -p tcp --dport 2223 -j ACCEPT
ufw delete allow from 192.0.2.8/29 to any port 2223 proto tcp
/bin/sh "$procedure" ufw-retire "$installation" 4 8444 "$scope"
if iptables -C ufw-user-input -d 192.0.2.5/32 -p tcp --dport 8444 -j ACCEPT 2>/dev/null; then exit 1; fi

# A missing control-plane acknowledgement rolls back the whole settings change.
install -d /etc/hysteria
printf '%s\n' 'listen: :9453' >/etc/hysteria/config.yaml
install -d /opt/lazgate/caddy-sites
printf '%s\n' 'previous Hysteria fragment' >/opt/lazgate/caddy-sites/hysteria.caddy
printf '%s\n' 'neighbour fragment' >/opt/lazgate/caddy-sites/lazgate.caddy
cat >/etc/systemd/system/lazgate-caddy.service <<'UNIT'
[Service]
ExecStart=/bin/sleep infinity
ExecReload=/bin/sh -ec 'systemctl is-active --quiet hysteria-server && systemctl is-active --quiet lazgate-hysteria-agent && touch /run/fixture-caddy-reloaded'
UNIT
for unit in hysteria-server lazgate-hysteria-agent; do
    printf '[Service]\nExecStart=/bin/sleep infinity\n' >"/etc/systemd/system/$unit.service"
done
systemctl daemon-reload
systemctl start hysteria-server lazgate-hysteria-agent lazgate-caddy
operation=cd5acb02-1648-48f2-a9ea-4c79af9523a9
recovery=lazgate-settings-hysteria-$operation
ufw allow from 192.0.2.16/29 to any port 2224 proto tcp
/bin/sh "$procedure" settings-begin "$installation" "$operation"
systemctl is-active --quiet "$recovery.timer"
systemctl is-enabled --quiet "$recovery.timer"
(
    export LAZGATE_SETTINGS_OPERATION="$operation"
    /bin/sh "$procedure" ufw-retire-switch "$installation" 4 9453 udp
    if iptables -C ufw-user-input -p udp --dport 9453 -j ACCEPT; then exit 1; fi
    digest=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
    receipt=$(/bin/sh "$procedure" ufw-open "$installation" 4 9454 "$digest" udp active settings)
    marker=$(printf '%s\n' "$receipt" | sed -n 's/^LAZGATE_UFW_APPLIED //p')
    /bin/sh "$procedure" ufw-confirm "$installation" 4 9454 "$marker" udp
)
printf '%s\n' 'listen: :9454' >/etc/hysteria/config.yaml
printf '%s\n' 'draft Hysteria fragment' >/opt/lazgate/caddy-sites/hysteria.caddy
ufw allow from 192.0.2.24/29 to any port 2225 proto tcp
# Advance only the fixture timer. systemd must start the recovery service.
timer_override="/etc/systemd/system/$recovery.timer.d"
install -d "$timer_override"
printf '[Timer]\nOnCalendar=\nOnActiveSec=1s\n' >"$timer_override/fixture.conf"
systemctl daemon-reload
systemctl restart "$recovery.timer"
for attempt in $(seq 1 50); do
    phase=$(/bin/sh "$procedure" settings-status "$installation" "$operation")
    if test "$phase" = 'LAZGATE_SETTINGS rolled-back'; then break; fi
    sleep 0.2
done
rm "$timer_override/fixture.conf"
rmdir "$timer_override"
/bin/sh "$procedure" finish-install
/bin/sh "$procedure" settings-status "$installation" "$operation" | grep -Fx 'LAZGATE_SETTINGS rolled-back'
test ! -e "/var/lib/systemd/timers/stamp-$recovery.timer"
grep -Fx 'listen: :9453' /etc/hysteria/config.yaml
grep -Fx 'previous Hysteria fragment' /opt/lazgate/caddy-sites/hysteria.caddy
grep -Fx 'neighbour fragment' /opt/lazgate/caddy-sites/lazgate.caddy
test -f /run/fixture-caddy-reloaded
systemctl is-active --quiet hysteria-server
systemctl is-active --quiet lazgate-hysteria-agent
if iptables -C ufw-user-input -p udp --dport 9454 -j ACCEPT; then exit 1; fi
iptables -C ufw-user-input -p udp --dport 9453 -j ACCEPT
iptables -C ufw-user-input -s 192.0.2.0/29 -p tcp --dport 2222 -j ACCEPT
iptables -C ufw-user-input -s 192.0.2.16/29 -p tcp --dport 2224 -j ACCEPT
iptables -C ufw-user-input -s 192.0.2.24/29 -p tcp --dport 2225 -j ACCEPT
iptables -S ufw-user-input | awk '/--dport 9453 / {old=NR} /--dport 2224 / {foreign=NR} END {exit !(old && old < foreign)}'
ufw delete allow from 192.0.2.16/29 to any port 2224 proto tcp
ufw delete allow from 192.0.2.24/29 to any port 2225 proto tcp

# Commit discards recovery without any further change to UFW or to the VPN files.
operation=4ac085e1-729c-4aaa-8396-d375d28eacff
/bin/sh "$procedure" settings-begin "$installation" "$operation"
before_commit=$(sha256sum /etc/ufw/user.rules /etc/hysteria/config.yaml)
/bin/sh "$procedure" settings-commit "$installation" "$operation"
test "$before_commit" = "$(sha256sum /etc/ufw/user.rules /etc/hysteria/config.yaml)"
/bin/sh "$procedure" settings-rollback "$installation" "$operation" | grep -Fx 'LAZGATE_SETTINGS committed'
test "$before_commit" = "$(sha256sum /etc/ufw/user.rules /etc/hysteria/config.yaml)"
systemctl stop lazgate-caddy
rm /opt/lazgate/caddy-sites/hysteria.caddy /opt/lazgate/caddy-sites/lazgate.caddy /etc/systemd/system/lazgate-caddy.service
/bin/sh "$procedure" resources
test ! -e "/var/lib/lazgate/ufw/$installation-4-9453.json"
test "$before" = "$(sha256sum /etc/ufw/user.rules | awk '{print $1}')"
iptables -C ufw-user-input -s 192.0.2.0/29 -p tcp --dport 2222 -j ACCEPT
`
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", id, "/bin/bash", "-s")
	cmd.Stdin = strings.NewReader(setup + stockHookScenario + snapshot + scenario)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("disposable Hysteria UFW lifecycle: %v\n%s", err, output)
	} else {
		t.Logf("%s", output)
	}
	if os.Getenv("LAZGATE_UFW_CRASH_TEST") == "1" {
		testUFWCrashRecovery(t, ctx, id)
	}
	if path := os.Getenv("LAZGATE_UFW_HYSTERIA_TEST_BINARY"); path != "" {
		testHysteriaWebRebind(t, ctx, id, path, "inactive")
	}
	if os.Getenv("LAZGATE_UFW_CADDY_TEST") == "1" {
		testSharedCaddyUFW(t, ctx, id)
	}
	if awgImage := os.Getenv("LAZGATE_UFW_AMNEZIA_TEST_IMAGE"); awgImage != "" {
		testAmneziaUFW(t, ctx, id, awgImage, "inactive")
	}
	if !reboot {
		if os.Getenv("LAZGATE_UFW_REINSTALL_TEST") == "1" {
			testUFWReinstall(t, ctx, id)
		}
		return
	}
	run := func(script string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "docker", "exec", "-i", id, "/bin/bash", "-s")
		cmd.Stdin = strings.NewReader(script)
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("disposable watchdog reboot: %v\n%s", err, output)
		}
		return string(output)
	}
	const beforeReboot = `set -eu
installation=7d673a85-aa39-4394-8909-1aa36b2e8c34
procedure=/var/lib/lazgate/uninstallers/hysteria/` + string(ProcedureVersion) + `.sh
digest=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
/bin/sh "$procedure" ufw-open "$installation" 4 9553 "$digest" udp active
`
	output := run(beforeReboot)
	lines := strings.Split(strings.TrimSpace(output), "\n")
	marker, ok := strings.CutPrefix(lines[len(lines)-1], "LAZGATE_UFW_APPLIED ")
	if !ok || len(marker) != 36 {
		t.Fatalf("missing watchdog receipt: %s", output)
	}
	stop, err := exec.CommandContext(ctx, "docker", "restart", "--time", "10", id).CombinedOutput()
	if err != nil {
		t.Fatalf("restart disposable systemd fixture: %v\n%s", err, stop)
	}
	run(`set -eu
state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) echo "Fixture systemd is $state" >&2; exit 1 ;; esac
systemctl is-active --quiet 'lazgate-ufw-` + marker + `.timer'
iptables -C ufw-user-input -p udp --dport 9553 -j ACCEPT
n=0
while test -e /var/lib/lazgate/ufw/7d673a85-aa39-4394-8909-1aa36b2e8c34-4-9553.json; do
    n=$((n+1))
    if test "$n" -gt 145; then
        journalctl -u 'lazgate-ufw-` + marker + `.service' --no-pager -n 40
        exit 1
    fi
    sleep 1
done
if iptables -C ufw-user-input -p udp --dport 9553 -j ACCEPT 2>/dev/null; then exit 1; fi
iptables -C ufw-user-input -s 192.0.2.0/29 -p tcp --dport 2222 -j ACCEPT
`)

}

func startUFWSystemdFixture(t *testing.T, ctx context.Context, image string) string {
	t.Helper()
	idBytes, err := exec.CommandContext(ctx, "docker", "run", "--rm", "-d", "--privileged",
		"--cgroupns=private", "--tmpfs", "/run", "--tmpfs", "/run/lock", "--entrypoint", "/sbin/init", image).Output()
	if err != nil {
		t.Fatal(err)
	}
	id := strings.TrimSpace(string(idBytes))
	t.Cleanup(func() {
		cleanup, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		_ = exec.CommandContext(cleanup, "docker", "stop", id).Run()
	})
	return id
}

func TestNativeVPNWithoutUFWDocker(t *testing.T) {
	image := os.Getenv("LAZGATE_UFW_SYSTEMD_TEST_IMAGE")
	hysteria := os.Getenv("LAZGATE_UFW_HYSTERIA_TEST_BINARY")
	amnezia := os.Getenv("LAZGATE_UFW_AMNEZIA_TEST_IMAGE")
	if image == "" || hysteria == "" || amnezia == "" {
		t.Skip("set the disposable systemd image, Hysteria binary and Amnezia tool image")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()
	for _, name := range []string{"Hysteria", "AmneziaWG"} {
		t.Run(name, func(t *testing.T) {
			id := startUFWSystemdFixture(t, ctx, image)
			cmd := exec.CommandContext(ctx, "docker", "exec", "-i", id, "/bin/bash", "-s")
			cmd.Stdin = strings.NewReader(`set -eu
for i in $(seq 1 50); do
    test ! -S /run/systemd/private || break
    sleep .1
done
state=$(systemctl is-system-running --wait || :)
case "$state" in running|degraded) ;; *) exit 1 ;; esac
apt-get update -qq
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq iproute2 openssl curl python3 iptables >/tmp/ufw-absent-apt.log 2>&1 || { cat /tmp/ufw-absent-apt.log; exit 1; }
if command -v ufw >/dev/null; then echo 'fixture already has UFW' >&2; exit 1; fi
`)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("clean native fixture: %v\n%s", err, out)
			}
			if name == "Hysteria" {
				testHysteriaWebRebind(t, ctx, id, hysteria, "absent")
			} else {
				testAmneziaUFW(t, ctx, id, amnezia, "absent")
			}
		})
	}
}

const stockHookScenario = `cat >/root/check-ufw-hooks <<'LAZGATE_TEST_HOOKS'
` + firewall.CheckStockUFWHooks + `
LAZGATE_TEST_HOOKS
# Touch the canonical chains through iptables, then exercise direct nft hooks.
for ipt in iptables ip6tables; do
    for table in filter nat raw mangle security; do
        "$ipt" -t "$table" -S >/dev/null
    done
done
/bin/sh /root/check-ufw-hooks
nft 'add chain ip filter fixture_regular'
/bin/sh /root/check-ufw-hooks
nft 'delete chain ip filter fixture_regular'
nft 'add chain ip filter fixture_hook { type filter hook input priority 10; policy accept; }'
if /bin/sh /root/check-ufw-hooks 2>/tmp/fixture-hooks-error; then exit 1; fi
grep -q 'nonstandard nftables base chain.*fixture_hook' /tmp/fixture-hooks-error
nft 'delete chain ip filter fixture_hook'
nft 'add table inet fixture_table'
if /bin/sh /root/check-ufw-hooks 2>/tmp/fixture-hooks-error; then exit 1; fi
grep -q 'nonstandard nftables table.*fixture_table' /tmp/fixture-hooks-error
nft 'delete table inet fixture_table'
/bin/sh /root/check-ufw-hooks
`

func testUFWCrashRecovery(t *testing.T, ctx context.Context, container string) {
	t.Helper()
	const scenario = `set -eu
owner=7d673a85-aa39-4394-8909-1aa36b2e8c34
procedure=/var/lib/lazgate/uninstallers/hysteria/` + string(ProcedureVersion) + `.sh
path=/var/lib/lazgate/ufw/$owner-4-9457.json
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq openssh-client openssh-server >/root/crash-ssh-packages 2>&1 || { cat /root/crash-ssh-packages; exit 1; }
ip netns add crash-ssh
ip link add crash0 type veth peer name crash-peer netns crash-ssh
ip addr add 192.0.2.1/29 dev crash0
ip link set crash0 up
ip -n crash-ssh addr add 192.0.2.2/29 dev crash-peer
ip -n crash-ssh link set crash-peer up
ssh-keygen -q -t ed25519 -N '' -f /root/crash-management
ssh-keygen -q -t ed25519 -N '' -f /root/crash-host
install -d /run/sshd
/usr/sbin/sshd -f /dev/null -h /root/crash-host \
  -o ListenAddress=192.0.2.1:2222 -o PermitRootLogin=prohibit-password \
  -o AuthorizedKeysFile=/root/crash-management.pub -o StrictModes=no \
  -o PidFile=/run/lazgate-crash-sshd.pid
printf '[192.0.2.1]:2222 %s\n' "$(cat /root/crash-host.pub)" >/root/crash-known-hosts
check_ssh() {
    ip netns exec crash-ssh ssh -F /dev/null -n -b 192.0.2.2 -p 2222 -o BatchMode=yes \
      -o ConnectTimeout=3 -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/root/crash-known-hosts \
      -i /root/crash-management root@192.0.2.1 true
}
check_ssh
cat >/root/crash-ufw.py <<'PYTHON'
import os
import pathlib
import sys
from unittest.mock import patch

procedure, stage, *args = sys.argv[1:]
source = pathlib.Path(procedure).read_text().splitlines()
first = next(i for i, line in enumerate(source) if "<<'LAZGATE_UNINSTALL_PYTHON'" in line)
last = source.index('LAZGATE_UNINSTALL_PYTHON', first + 1)
scope = {"__name__": "ufw_fixture"}
exec(compile("\n".join(source[first + 1:last]), procedure, "exec"), scope)
functions = {
    "pending": "save_ufw_record", "arm": "ufw_arm_watchdog", "append": "ufw_change_listener",
    "applied": "save_ufw_record", "confirmed": "save_ufw_record", "disarm": "ufw_disarm_watchdog",
    "removing": "save_ufw_record", "remove-rule": "ufw_change_listener", "remove-record": "remove",
}
key = functions[stage]
original = scope[key]

def crash_after(*values, **kwargs):
    result = original(*values, **kwargs)
    if key == "save_ufw_record" and values[0]["phase"] != stage:
        return result
    if key == "remove" and not values[0].endswith("-4-9457.json"):
        return result
    os._exit(79)

with patch.dict(scope, {key: crash_after}), patch.object(sys, "argv", [procedure, "hysteria", *args]):
    scope["main"]()
PYTHON
digest() { sha256sum /etc/ufw/user.rules | awk '{print $1}'; }
marker() { python3 -c 'import json,sys; print(json.load(open(sys.argv[1]))["marker"])' "$path"; }
open() { /bin/sh "$procedure" ufw-open "$owner" 4 9457 "$(digest)" udp active; }
crash() {
    stage=$1
    shift
    code=0
    python3 /root/crash-ufw.py "$procedure" "$stage" "$@" >/tmp/crash-ufw.log 2>&1 || code=$?
    test "$code" = 79 || { cat /tmp/crash-ufw.log; exit 1; }
    check_ssh
}
before=$(digest)
for stage in pending arm append applied confirmed disarm removing remove-rule remove-record; do
    case "$stage" in
      pending|arm|append|applied) crash "$stage" ufw-open "$owner" 4 9457 "$(digest)" udp active ;;
    esac
    open >/dev/null
    case "$stage" in
      confirmed|disarm) crash "$stage" ufw-confirm "$owner" 4 9457 "$(marker)" udp ;;
    esac
    /bin/sh "$procedure" ufw-confirm "$owner" 4 9457 "$(marker)" udp >/dev/null
    test "$(iptables -S ufw-user-input | grep -c -- '--dport 9457 -j ACCEPT')" = 1
    case "$stage" in
      removing|remove-rule|remove-record) crash "$stage" ufw-retire "$owner" 4 9457 udp ;;
    esac
    /bin/sh "$procedure" ufw-retire "$owner" 4 9457 udp >/dev/null
    test ! -f "$path"
    test "$before" = "$(digest)"
    iptables -C ufw-user-input -s 192.0.2.0/29 -p tcp --dport 2222 -j ACCEPT
    check_ssh
    printf 'Recovered from %s with unchanged external SSH rule\n' "$stage"
done
open >/dev/null
/bin/sh "$procedure" ufw-confirm "$owner" 4 9457 "$(marker)" udp >/dev/null
crash removing ufw-retire-switch "$owner" 4 9457 udp
switch_open() { /bin/sh "$procedure" ufw-open "$owner" 4 9457 "$(digest)" udp active settings; }
if switch_open >/tmp/crash-ufw.log 2>&1; then exit 1; fi
grep -q 'interrupted UFW port removal completed' /tmp/crash-ufw.log
switch_open >/dev/null
/bin/sh "$procedure" ufw-confirm "$owner" 4 9457 "$(marker)" udp >/dev/null
iptables -C ufw-user-input -p udp --dport 9457 -j ACCEPT
/bin/sh "$procedure" ufw-retire "$owner" 4 9457 udp >/dev/null
test "$before" = "$(digest)"
check_ssh
printf 'Rollback reopened a port after an interrupted switch removal\n'
kill "$(cat /run/lazgate-crash-sshd.pid)"
for i in $(seq 1 50); do
    test -n "$(ss -H -ltn 'sport = :2222')" || break
    sleep .1
done
test -z "$(ss -H -ltn 'sport = :2222')"
ip netns del crash-ssh
`
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", container, "/bin/bash", "-s")
	cmd.Stdin = strings.NewReader(scenario)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("UFW crash recovery on disposable host: %v\n%s", err, output)
	} else {
		t.Logf("%s", output)
	}
}

func testUFWReinstall(t *testing.T, ctx context.Context, container string) {
	t.Helper()
	script := "set -eu\n" + PrepareScript(Cascade) + FinishScript(Cascade) + FinishScript(Hysteria) +
		`DEBIAN_FRONTEND=noninteractive apt-get install -y -qq openssh-client openssh-server sudo >/tmp/ufw-test-ssh.log 2>&1 || { tail -n 40 /tmp/ufw-test-ssh.log; exit 1; }
owner=7d673a85-aa39-4394-8909-1aa36b2e8c34
replacement=9cebae6f-6a5a-45bf-80d5-507162b45781
operation=24150920-50fc-4ed1-9303-d81cc2258a52
procedure=/var/lib/lazgate/uninstallers/hysteria/` + string(ProcedureVersion) + `.sh
user=lazgate-hysteria-agent
useradd --system --create-home --home-dir "/home/$user" --shell /bin/bash "$user"
install -d -m 700 -o "$user" -g "$user" "/home/$user/.ssh"
ssh-keygen -q -t ed25519 -N '' -f /tmp/lazgate-reinstall-identity
install -m 600 -o "$user" -g "$user" /tmp/lazgate-reinstall-identity.pub "/home/$user/.ssh/authorized_keys"
printf '%s ALL=(root) NOPASSWD:ALL\n' "$user" > "/etc/sudoers.d/$user"
chmod 440 "/etc/sudoers.d/$user"
ssh-keygen -q -t ed25519 -N '' -f /tmp/lazgate-reinstall-host-key
install -d /run/sshd
ip netns add reinstall-ssh
ip link add reinstall0 type veth peer name ssh-peer
ip link set ssh-peer netns reinstall-ssh
ip addr add 192.0.2.1/29 dev reinstall0
ip link set reinstall0 up
ip -n reinstall-ssh addr add 192.0.2.2/29 dev ssh-peer
ip -n reinstall-ssh link set ssh-peer up
ip -n reinstall-ssh link set lo up
/usr/sbin/sshd -f /dev/null -h /tmp/lazgate-reinstall-host-key -p 2222 -o ListenAddress=192.0.2.1 -o UsePAM=yes -o PasswordAuthentication=no
printf '[192.0.2.1]:2222 %s\n' "$(cut -d' ' -f1,2 /tmp/lazgate-reinstall-host-key.pub)" > /tmp/lazgate-reinstall-known-hosts
fresh_ssh() {
    ip netns exec reinstall-ssh ssh -F /dev/null -o BatchMode=yes -o ConnectTimeout=3 -o IdentitiesOnly=yes \
      -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/tmp/lazgate-reinstall-known-hosts \
      -i /tmp/lazgate-reinstall-identity -p 2222 "$user@192.0.2.1" 'sudo -n id -u'
}
test "$(fresh_ssh)" = 0
before=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
receipt=$(/bin/sh "$procedure" ufw-open "$owner" 4 9458 "$before" udp active)
recovery=$(printf '%s\n' "$receipt" | sed -n 's/^LAZGATE_UFW_APPLIED //p')
if ip netns exec reinstall-ssh ssh -F /dev/null -o BatchMode=yes -o ConnectTimeout=3 -o IdentitiesOnly=yes \
  -o StrictHostKeyChecking=yes -o UserKnownHostsFile=/tmp/lazgate-reinstall-known-hosts \
  -i /tmp/lazgate-reinstall-identity -p 2222 "$user@192.0.2.1" \
  'sudo -n systemd-run --quiet --no-block --unit=lazgate-test-ufw-reload /bin/sh -ec "ufw reload; touch /run/lazgate-test-ufw-reloaded"; sudo -n kill -KILL "$PPID"'; then
    echo 'fixture SSH did not disconnect' >&2
    exit 1
fi
for i in $(seq 1 50); do
    test ! -f /run/lazgate-test-ufw-reloaded || break
    sleep .1
done
test -f /run/lazgate-test-ufw-reloaded
test "$(fresh_ssh)" = 0
systemctl is-active --quiet "lazgate-ufw-$recovery.timer"
systemctl start "lazgate-ufw-$recovery.service"
test "$before" = "$(sha256sum /etc/ufw/user.rules | awk '{print $1}')"
test "$(fresh_ssh)" = 0
receipt=$(/bin/sh "$procedure" ufw-open "$owner" 4 8446 "$before" udp active)
marker=$(printf '%s\n' "$receipt" | sed -n 's/^LAZGATE_UFW_APPLIED //p')
/bin/sh "$procedure" ufw-confirm "$owner" 4 8446 "$marker"
printf 'ACK\n' | systemd-run --quiet --wait --pipe --collect --unit=lazgate-test-ufw-reinstall \
  --setenv=LAZGATE_REINSTALL_NEXT="$replacement" --setenv=LAZGATE_OPERATION_ID="$operation" \
  --setenv=LAZGATE_OPERATION_KIND=hysteria2.reinstall /bin/sh "$procedure" cleanup "$owner"
test "$(fresh_ssh)" = 0
test "$(cat "/var/lib/lazgate-provisioning/owners/$user")" = "$replacement"
test "$before" = "$(sha256sum /etc/ufw/user.rules | awk '{print $1}')"
printf 'ACK\n' | systemd-run --quiet --wait --pipe --collect --unit=lazgate-test-ufw-uninstall \
  /bin/sh "$procedure" cleanup "$replacement"
if getent passwd "$user"; then exit 1; fi
if fresh_ssh; then exit 1; fi
test "$before" = "$(sha256sum /etc/ufw/user.rules | awk '{print $1}')"
iptables -C ufw-user-input -s 192.0.2.0/29 -p tcp --dport 2222 -j ACCEPT
`
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", container, "/bin/bash", "-s")
	cmd.Stdin = strings.NewReader(script)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("UFW cleanup with retained management access: %v\n%s", err, output)
	}
}

func testAmneziaUFW(t *testing.T, ctx context.Context, container, image, mode string) {
	t.Helper()
	const owner = "7da87d41-064c-457a-9916-1d0f527c670f"
	prepareNativeVPNFixture(t, ctx, container, Amnezia, util.MustParse(owner))
	archive, err := exec.CommandContext(ctx, "docker", "run", "--rm", "--network", "none", "--entrypoint", "tar", image,
		"-C", "/usr/local/bin", "-cf", "-", "awg", "awg-quick", "amneziawg-go").Output()
	if err != nil {
		t.Fatal(err)
	}
	extract := exec.CommandContext(ctx, "docker", "exec", "-i", container, "tar", "-C", "/usr/local/bin", "-xf", "-")
	extract.Stdin = bytes.NewReader(archive)
	if out, err := extract.CombinedOutput(); err != nil {
		t.Fatalf("install disposable AmneziaWG tools: %v\n%s", err, out)
	}
	script := "set -eu\n" + FinishScript(Amnezia) +
		`mode=` + mode + `
owner=` + owner + `
procedure=/var/lib/lazgate/uninstallers/amnezia/` + string(ProcedureVersion) + `.sh
id -u lazgate-amnezia-agent >/dev/null 2>&1 || useradd --system lazgate-amnezia-agent
umask 077
install -d /etc/amnezia/amneziawg /tmp/ufw-awg-fixture
cd /tmp/ufw-awg-fixture
awg genkey > server.key
awg genkey > peer.key
awg pubkey <server.key >server.pub
awg pubkey <peer.key >peer.pub
install -d /dev/net
test -c /dev/net/tun || mknod /dev/net/tun c 10 200
ip netns add awg-client
ip link add underlay type veth peer name under-c
ip link set under-c netns awg-client
ip addr add 192.0.2.9/30 dev underlay
ip link set underlay up
ip -n awg-client addr add 192.0.2.10/30 dev under-c
ip -n awg-client link set lo up
ip -n awg-client link set under-c up
ip netns add awg-target
ip link add awg-wan type veth peer name wan-peer
ip link set wan-peer netns awg-target
ip addr add 198.51.100.1/30 dev awg-wan
ip -6 addr add 2001:db8:18::1/64 dev awg-wan nodad
ip link set awg-wan up
ip -n awg-target addr add 198.51.100.2/30 dev wan-peer
ip -n awg-target -6 addr add 2001:db8:18::2/64 dev wan-peer nodad
ip -n awg-target link set lo up
ip -n awg-target link set wan-peer up
ip netns exec awg-target python3 -m http.server 28442 --bind 198.51.100.2 > echo.log 2>&1 </dev/null &
ip netns exec awg-target python3 -m http.server 28442 --bind 2001:db8:18::2 > echo6.log 2>&1 </dev/null &
sysctl -qw net.ipv4.ip_forward=1
sysctl -qw net.ipv6.conf.all.forwarding=1
conf=/etc/amnezia/amneziawg/awg0.conf
cat > "$conf" <<EOF
[Interface]
Address = 10.77.0.1/24, fd77::1/64
ListenPort = 51820
PrivateKey = $(cat server.key)
PostUp = iptables -t nat -A POSTROUTING -s 10.77.0.0/24 ! -o awg0 -m comment --comment lazgate-awg -j MASQUERADE
PostDown = iptables -t nat -D POSTROUTING -s 10.77.0.0/24 ! -o awg0 -m comment --comment lazgate-awg -j MASQUERADE
PostUp = ip6tables -t nat -A POSTROUTING -s fd77::/64 ! -o awg0 -m comment --comment lazgate-awg -j MASQUERADE
PostDown = ip6tables -t nat -D POSTROUTING -s fd77::/64 ! -o awg0 -m comment --comment lazgate-awg -j MASQUERADE
[Peer]
PublicKey = $(cat peer.pub)
AllowedIPs = 10.77.0.2/32, fd77::2/128
EOF
open() {
    family=$1
    port=$2
    scope=$3
    file=/etc/ufw/user.rules
    if test "$family" = 6; then file=/etc/ufw/user6.rules; fi
    digest=$(sha256sum "$file" | awk '{print $1}')
    receipt=$(/bin/sh "$procedure" ufw-open "$owner" "$family" "$port" "$digest" "$scope" "$mode")
    marker=$(printf '%s\n' "$receipt" | sed -n 's/^LAZGATE_UFW_APPLIED //p')
    /bin/sh "$procedure" ufw-confirm "$owner" "$family" "$port" "$marker" "$scope"
}
if test "$mode" = inactive; then
    ufw disable
    open 4 51820 udp
    open 4 1 route/awg0/awg-wan/10.77.0.0/24
    open 6 1 route/awg0/awg-wan/fd77::/64
    test "$(LC_ALL=C ufw status)" = 'Status: inactive'
fi
awg-quick up "$conf"
ip netns exec awg-client amneziawg-go wp0
ip -n awg-client addr add 10.77.0.2/24 dev wp0
ip -n awg-client -6 addr add fd77::2/64 dev wp0 nodad
ip -n awg-client link set wp0 up
connect_peer() {
    ip netns exec awg-client awg set wp0 private-key /tmp/ufw-awg-fixture/peer.key peer "$(cat server.pub)" allowed-ips 198.51.100.2/32,2001:db8:18::2/128 endpoint 192.0.2.9:51820 persistent-keepalive 1
}
connect_peer
ip -n awg-client route add 198.51.100.2/32 dev wp0
ip -n awg-client -6 route add 2001:db8:18::2/128 dev wp0
probe6() { ip netns exec awg-client curl --noproxy '*' -fsS --max-time 5 'http://[2001:db8:18::2]:28442/' -o /dev/null; }
probe() { ip netns exec awg-client curl -fsS --max-time 5 http://198.51.100.2:28442/ -o /dev/null; }
probe
probe6
if test "$mode" = absent; then
    if command -v ufw >/dev/null; then exit 1; fi
    echo 'AmneziaWG sent IPv4 and IPv6 without UFW'
    exit 0
fi
ufw --force enable
probe
probe6
if iptables -S | grep -q -- '--comment lazgate-awg'; then exit 1; fi
iptables -t nat -C POSTROUTING -s 10.77.0.0/24 ! -o awg0 -m comment --comment lazgate-awg -j MASQUERADE
if iptables -t nat -C POSTROUTING -s 10.77.0.0/24 -o awg-wan -m comment --comment lazgate-awg -j MASQUERADE; then exit 1; fi
probe
awg-quick down "$conf"
awg-quick up "$conf"
ufw reload
ip netns exec awg-client awg set wp0 peer "$(cat server.pub)" remove
connect_peer
probe || {
    awg show awg0 transfer
    ip netns exec awg-client awg show wp0 transfer
    iptables -vnL ufw-user-forward
    iptables -t nat -vnL POSTROUTING
    tail -n 10 echo.log
    exit 1
}
probe6
grep -q '^2001:db8:18::1 ' echo6.log
grep -q '^198.51.100.1 ' echo.log
ip -n awg-client route replace 198.51.100.2/32 via 192.0.2.9 dev under-c
if probe; then echo 'UFW permitted unrelated routed traffic' >&2; exit 1; fi
iptables -C ufw-user-input -s 192.0.2.0/29 -p tcp --dport 2222 -j ACCEPT

# Drive rollback with an actual AmneziaWG interface. The Docker host uses
# the userspace driver, whose sockets the settings retire probe cannot own.
awg-quick down "$conf"
cat >/etc/systemd/system/awg-quick@awg0.service <<'UNIT'
[Service]
Type=oneshot
RemainAfterExit=yes
ExecStart=/usr/local/bin/awg-quick up awg0
ExecStop=/usr/local/bin/awg-quick down awg0
UNIT
printf '[Service]\nExecStart=/bin/sleep infinity\n' >/etc/systemd/system/lazgate-amnezia-agent.service
systemctl daemon-reload
systemctl start awg-quick@awg0 lazgate-amnezia-agent
operation=64e92ada-17c5-430d-a53c-72a13c2609cb
mode=active
/bin/sh "$procedure" settings-begin "$owner" "$operation"
systemctl stop awg-quick@awg0
(
    export LAZGATE_SETTINGS_OPERATION="$operation"
    /bin/sh "$procedure" ufw-retire "$owner" 4 51820 udp
    /bin/sh "$procedure" ufw-retire-routes "$owner"
    open 4 51821 udp
    open 4 1 route/awg0/awg-wan/10.77.0.0/24
)
sed -i 's/ListenPort = 51820/ListenPort = 51821/' "$conf"
systemctl start awg-quick@awg0
test "$(awg show awg0 listen-port)" = 51821
recovery=lazgate-settings-amnezia-$operation
systemctl start "$recovery.service" || { journalctl -u "$recovery.service" --no-pager -n 50; exit 1; }
/bin/sh "$procedure" settings-status "$owner" "$operation" | grep -Fx 'LAZGATE_SETTINGS rolled-back'
test "$(awg show awg0 listen-port)" = 51820
if iptables -C ufw-user-input -p udp --dport 51821 -j ACCEPT; then exit 1; fi
iptables -C ufw-user-input -p udp --dport 51820 -j ACCEPT
iptables -C ufw-user-forward -i awg0 -o awg-wan -s 10.77.0.0/24 -j ACCEPT
ip6tables -C ufw6-user-forward -i awg0 -o awg-wan -s fd77::/64 -j ACCEPT
ip -n awg-client route replace 198.51.100.2/32 dev wp0
ip netns exec awg-client awg set wp0 peer "$(cat server.pub)" remove
connect_peer
probe
probe6
echo 'AmneziaWG local rollback restored listen port, UFW routes and IPv4/IPv6 packet forwarding'
`
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", container, "/bin/bash", "-s")
	cmd.Stdin = strings.NewReader(script)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("AmneziaWG clean UFW setup: %v\n%s", err, output)
	} else {
		t.Logf("%s", output)
	}
}

func testSharedCaddyUFW(t *testing.T, ctx context.Context, container string) {
	t.Helper()
	const shoesOwner = "a747f166-db29-4022-a5fc-9923be681c3c"
	const masqueOwner = "8a4351d4-0b38-465e-8785-99ad542351b3"
	script := "set -eu\n" + PrepareScript(Caddy) + FinishScript(Caddy) + PrepareScript(Cascade) + FinishScript(Cascade) +
		PrepareInstallationScript(Shoes, util.MustParse(shoesOwner)) + FinishScript(Shoes) + PrepareInstallationScript(Masque, util.MustParse(masqueOwner)) + FinishScript(Masque) + FinishScript(Hysteria) +
		`set -x
DEBIAN_FRONTEND=noninteractive apt-get install -y -qq caddy >/tmp/ufw-test-caddy.log 2>&1 || { tail -n 40 /tmp/ufw-test-caddy.log; exit 1; }
systemctl stop caddy.service
hysteria=7d673a85-aa39-4394-8909-1aa36b2e8c34
shoes=` + shoesOwner + `
masque=` + masqueOwner + `
procedures=/var/lib/lazgate/uninstallers
hysteria_script="$procedures/hysteria/` + string(ProcedureVersion) + `.sh"
shoes_script="$procedures/shoes/` + string(ProcedureVersion) + `.sh"
masque_script="$procedures/masque/` + string(ProcedureVersion) + `.sh"
before=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
receipt=$(/bin/sh "$hysteria_script" ufw-open "$hysteria" 4 80 "$before" tcp active)
marker=$(printf '%s\n' "$receipt" | sed -n 's/^LAZGATE_UFW_APPLIED //p')
/bin/sh "$hysteria_script" ufw-confirm "$hysteria" 4 80 "$marker" tcp
install -d /opt/lazgate/bin /opt/lazgate/caddy-sites
install /usr/bin/caddy /opt/lazgate/bin/caddy
cat > /opt/lazgate/Caddyfile <<'EOF'
{
  servers {
    protocols h1 h2
  }
}
import /opt/lazgate/caddy-sites/*.caddy
EOF
cat > /etc/systemd/system/lazgate-caddy.service <<'EOF'
[Service]
ExecStart=/opt/lazgate/bin/caddy run --config /opt/lazgate/Caddyfile --adapter caddyfile
ExecReload=/opt/lazgate/bin/caddy reload --config /opt/lazgate/Caddyfile --adapter caddyfile
EOF
for profile in hysteria masque shoes; do
    cat > "/opt/lazgate/caddy-sites/$profile.caddy" <<EOF
# LazGate route owner: $profile
http://$profile.localhost {
  handle /.well-known/acme-challenge/* {
    respond "$profile"
  }
}
EOF
done
cat > /opt/lazgate/caddy-sites/lazgate.caddy <<'EOF'
http://panel.localhost {
  respond "panel"
}
https://panel.localhost {
  tls internal
  respond "secure-panel"
}
EOF
cat >> /opt/lazgate/caddy-sites/shoes.caddy <<'EOF'
https://shoes.localhost {
  tls internal
  respond "secure-shoes"
}
EOF
systemctl daemon-reload
mv /opt/lazgate/caddy-sites/shoes.caddy /run/shoes.pending
systemctl start lazgate-caddy.service
challenge() { curl --fail --silent --retry 5 --retry-connrefused -H "Host: $1.localhost" http://127.0.0.1/.well-known/acme-challenge/test; }
test "$(challenge hysteria)" = hysteria
test "$(challenge masque)" = masque
secure() { curl --fail --silent --insecure --retry 5 --retry-connrefused --resolve "$1.localhost:443:127.0.0.1" "https://$1.localhost/"; }
test "$(secure panel)" = secure-panel
# The new website isn't published yet. Only the verified Caddy listener
# can share either socket. IPv4 below tests transfer in the other direction.
for port in 80 443; do
    digest=$(sha256sum /etc/ufw/user6.rules | awk '{print $1}')
    if /bin/sh "$shoes_script" ufw-open "$shoes" 6 "$port" "$digest" tcp active; then exit 1; fi
    receipt=$(/bin/sh "$shoes_script" ufw-open "$shoes" 6 "$port" "$digest" tcp active shared-caddy)
    marker=$(printf '%s\n' "$receipt" | sed -n 's/^LAZGATE_UFW_APPLIED //p')
    /bin/sh "$shoes_script" ufw-confirm "$shoes" 6 "$port" "$marker" tcp
    ip6tables -C ufw6-user-input -p tcp --dport "$port" -j ACCEPT
done
mv /run/shoes.pending /opt/lazgate/caddy-sites/shoes.caddy
systemctl reload lazgate-caddy.service
# Automatic shared HTTPS is staged while the panel already owns the socket
# and before the Hysteria HTTPS fragment is published.
digest=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
receipt=$(/bin/sh "$hysteria_script" ufw-open "$hysteria" 4 443 "$digest" tcp active shared-https)
marker=$(printf '%s\n' "$receipt" | sed -n 's/^LAZGATE_UFW_APPLIED //p')
/bin/sh "$hysteria_script" ufw-confirm "$hysteria" 4 443 "$marker" tcp
cat >> /opt/lazgate/caddy-sites/hysteria.caddy <<'EOF'
https://hysteria.localhost {
  tls internal
  respond "secure-hysteria"
}
EOF
systemctl reload lazgate-caddy.service
test "$(secure hysteria)" = secure-hysteria
/bin/sh "$hysteria_script" resources
test "$(secure panel)" = secure-panel
test -f "/var/lib/lazgate/ufw/$shoes-4-443-tcp.json"
test "$(secure shoes)" = secure-shoes
iptables -C ufw-user-input -p tcp --dport 443 -j ACCEPT
test ! -e "/var/lib/lazgate/ufw/$hysteria-4-80-tcp.json"
test -f "/var/lib/lazgate/ufw/$masque-4-80-tcp.json"
iptables -C ufw-user-input -p tcp --dport 80 -j ACCEPT
test "$(challenge masque)" = masque
/bin/sh "$masque_script" resources
test ! -e "/var/lib/lazgate/ufw/$masque-4-80-tcp.json"
test -f "/var/lib/lazgate/ufw/$shoes-4-80-tcp.json"
test "$(challenge shoes)" = shoes
test "$(secure shoes)" = secure-shoes
/bin/sh "$shoes_script" resources
test ! -e "/var/lib/lazgate/ufw/$shoes-4-80-tcp.json"
test ! -e "/var/lib/lazgate/ufw/$shoes-4-443-tcp.json"
test -f /var/lib/lazgate/ufw-caddy/4-443.json
test "$(secure panel)" = secure-panel
test -f /var/lib/lazgate/ufw-caddy/4.json
iptables -C ufw-user-input -p tcp --dport 80 -j ACCEPT
test "$(challenge panel)" = panel
rm /opt/lazgate/caddy-sites/lazgate.caddy
/bin/sh "$procedures/caddy/` + string(ProcedureVersion) + `.sh" collect-shared
test ! -e /var/lib/lazgate/ufw-caddy
test ! -e /etc/systemd/system/lazgate-caddy.service
test "$before" = "$(sha256sum /etc/ufw/user.rules | awk '{print $1}')"
iptables -C ufw-user-input -s 192.0.2.0/29 -p tcp --dport 2222 -j ACCEPT
`
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", container, "/bin/bash", "-s")
	cmd.Stdin = strings.NewReader(script)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("shared Hysteria, MASQUE, Shoes and Caddy UFW lifecycle: %v\n%s", err, output)
	} else {
		t.Logf("%s", output)
	}
}

func prepareNativeVPNFixture(t *testing.T, ctx context.Context, container string, component Component, owner util.UUID) {
	t.Helper()
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", container, "/bin/bash", "-s")
	cmd.Stdin = strings.NewReader("set -eu\n" + PrepareInstallationScript(component, owner))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("claim native VPN on disposable host: %v\n%s", err, out)
	}
}

func testHysteriaWebRebind(t *testing.T, ctx context.Context, container, binary, mode string) {
	t.Helper()
	const owner = "7d673a85-aa39-4394-8909-1aa36b2e8c34"
	prepareNativeVPNFixture(t, ctx, container, Hysteria, util.MustParse(owner))
	if out, err := exec.CommandContext(ctx, "docker", "cp", binary, container+":/usr/local/bin/hysteria").CombinedOutput(); err != nil {
		t.Fatalf("copy fixture Hysteria binary: %v\n%s", err, out)
	}
	script := `set -eux
mode=` + mode + `
owner=` + owner + `
procedure=/var/lib/lazgate/uninstallers/hysteria/` + string(ProcedureVersion) + `.sh
open() {
    port=$1
    shift
    family=${UFW_FAMILY:-4}
    file=/etc/ufw/user.rules
    if test "$family" = 6; then file=/etc/ufw/user6.rules; fi
    digest=$(sha256sum "$file" | awk '{print $1}')
    receipt=$(/bin/sh "$procedure" ufw-open "$owner" "$family" "$port" "$digest" "$@")
    marker=$(printf '%s\n' "$receipt" | sed -n 's/^LAZGATE_UFW_APPLIED //p')
    /bin/sh "$procedure" ufw-confirm "$owner" "$family" "$port" "$marker" "$1"
}
chmod 755 /usr/local/bin/hysteria
install -d /etc/hysteria
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=fixture.localhost -keyout /etc/hysteria/key.pem -out /etc/hysteria/cert.pem
cat > /etc/systemd/system/hysteria-server.service <<'UNIT'
[Service]
ExecStart=/usr/local/bin/hysteria server --config /etc/hysteria/config.yaml
UNIT
ip netns add hy-web
ip link add hyweb0 type veth peer name hy-peer netns hy-web
ip addr add 192.0.2.1/29 dev hyweb0
ip addr add 192.0.2.2/29 dev hyweb0
ip -6 addr add 2001:db8:18::1/64 dev hyweb0 nodad
ip link set hyweb0 up
ip -n hy-web addr add 192.0.2.3/29 dev hy-peer
ip -n hy-web -6 addr add 2001:db8:18::2/64 dev hy-peer nodad
ip -n hy-web link set hy-peer up
write_config() {
    cat > /etc/hysteria/config.yaml <<CONFIG
listen: :8447
tls:
  cert: /etc/hysteria/cert.pem
  key: /etc/hysteria/key.pem
auth:
  type: password
  password: fixture
masquerade:
  type: string
  string:
    content: hysteria
  listenHTTPS: "$1:8446"
CONFIG
}
probe() { ip netns exec hy-web curl -kfsS --retry 4 --retry-connrefused --retry-delay 1 --connect-timeout 2 --max-time 3 "https://$1:8446/"; }
cat > /tmp/ufw-hysteria-client.yaml <<'CONFIG'
server: 192.0.2.1:8447
auth: fixture
tls:
  insecure: true
CONFIG
probe_quic() {
    ip netns exec hy-web timeout 10 /usr/local/bin/hysteria -c /tmp/ufw-hysteria-client.yaml ping 192.0.2.1:8446
}
if test "$mode" = absent; then
    write_config ''
    systemctl daemon-reload
    systemctl start hysteria-server
    test "$(probe 192.0.2.1)" = hysteria
    probe_quic
    if command -v ufw >/dev/null; then exit 1; fi
    echo 'Hysteria reached via QUIC and HTTPS without UFW'
    exit 0
fi
ufw disable
open 8447 udp inactive
open 8446 tcp inactive
UFW_FAMILY=6 open 8446 tcp inactive
test "$(LC_ALL=C ufw status)" = 'Status: inactive'
write_config ''
systemctl daemon-reload
systemctl start hysteria-server
test "$(probe 192.0.2.1)" = hysteria || { journalctl -u hysteria-server --no-pager -n 40; exit 1; }
ufw --force enable
test "$(probe 192.0.2.1)" = hysteria
test "$(probe 192.0.2.2)" = hysteria
test "$(probe '[2001:db8:18::1]')" = hysteria
probe_quic
scope=bind/tcp/192.0.2.1/32
open 8446 "$scope" active rebind
iptables -C ufw-user-input -p tcp --dport 8446 -j ACCEPT
digest=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
# Before actual publication, retiring the wildcard must be refused.
if /bin/sh "$procedure" ufw-retire-rebound "$owner" 4 8446 tcp "$digest" active 192.0.2.1; then exit 1; fi
write_config 192.0.2.1
systemctl restart hysteria-server
test "$(probe 192.0.2.1)" = hysteria
/bin/sh "$procedure" ufw-retire-rebound "$owner" 4 8446 tcp "$digest" active 192.0.2.1
iptables -C ufw-user-input -d 192.0.2.1/32 -p tcp --dport 8446 -j ACCEPT
if iptables -C ufw-user-input -p tcp --dport 8446 -j ACCEPT 2>/dev/null; then exit 1; fi
ufw reload
test "$(probe 192.0.2.1)" = hysteria
probe_quic
if probe 192.0.2.2; then exit 1; fi
# Restoring the previous wildcard on rollback must retire the new bound rule.
open 8446 tcp active rebind
write_config ''
systemctl restart hysteria-server
test "$(probe 192.0.2.2)" = hysteria
digest=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
/bin/sh "$procedure" ufw-retire-rebound "$owner" 4 8446 "$scope" "$digest" active ''
if iptables -C ufw-user-input -d 192.0.2.1/32 -p tcp --dport 8446 -j ACCEPT 2>/dev/null; then exit 1; fi
iptables -C ufw-user-input -p tcp --dport 8446 -j ACCEPT
digest6=$(sha256sum /etc/ufw/user6.rules | awk '{print $1}')
if /bin/sh "$procedure" ufw-retire-rebound "$owner" 6 8446 tcp "$digest6" active 0.0.0.0; then
    echo 'dual-stack socket was mistaken for IPv4-only' >&2
    exit 1
fi
write_config 0.0.0.0
systemctl restart hysteria-server
test "$(probe 192.0.2.1)" = hysteria
/bin/sh "$procedure" ufw-retire-rebound "$owner" 6 8446 tcp "$digest6" active 0.0.0.0
if ip6tables -C ufw6-user-input -p tcp --dport 8446 -j ACCEPT 2>/dev/null; then exit 1; fi
iptables -C ufw-user-input -p tcp --dport 8446 -j ACCEPT
if probe '[2001:db8:18::1]'; then exit 1; fi
UFW_FAMILY=6 open 8446 tcp active rebind
write_config '[::]'
systemctl restart hysteria-server
for attempt in $(seq 1 50); do
    if ss -H -6 -ltnpe 'sport = :8446' | grep -q 'v6only:1'; then break; fi
    sleep .1
done
digest4=$(sha256sum /etc/ufw/user.rules | awk '{print $1}')
/bin/sh "$procedure" ufw-retire-rebound "$owner" 4 8446 tcp "$digest4" active ::
if iptables -C ufw-user-input -p tcp --dport 8446 -j ACCEPT 2>/dev/null; then exit 1; fi
ip6tables -C ufw6-user-input -p tcp --dport 8446 -j ACCEPT
test "$(probe '[2001:db8:18::1]')" = hysteria
if probe 192.0.2.1; then exit 1; fi
# Cleanup cannot claim a permission owned by the operator.
ufw allow 8448/tcp
/bin/sh "$procedure" ufw-inspect "$owner" 4 8448 tcp | grep -Fx 'LAZGATE_UFW_RECORD absent'
/bin/sh "$procedure" resources
iptables -C ufw-user-input -p tcp --dport 8448 -j ACCEPT
iptables -C ufw-user-input -s 192.0.2.0/29 -p tcp --dport 2222 -j ACCEPT
ufw delete allow 8448/tcp
ip netns del hy-web
`
	cmd := exec.CommandContext(ctx, "docker", "exec", "-i", container, "/bin/bash", "-s")
	cmd.Stdin = strings.NewReader(script)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("clean native Hysteria UFW settings lifecycle: %v\n%s", err, output)
	} else {
		t.Logf("%s", output)
	}
}

func TestShoesSharedCaddyUFWAdmission(t *testing.T) {
	id := util.New()
	for _, tc := range []struct {
		component Component
		port      uint16
		transport firewall.Transport
		scope     string
		valid     bool
	}{
		{Shoes, 80, firewall.TCP, "shared-caddy", true},
		{Shoes, 443, firewall.TCP, "shared-caddy", true},
		{Shoes, 8443, firewall.TCP, "shared-caddy", false},
		{Shoes, 443, firewall.UDP, "shared-caddy", false},
		{Shoes, 443, firewall.TCP, "rebind", false},
		{Masque, 443, firewall.TCP, "shared-caddy", false},
		{Hysteria, 443, firewall.TCP, "shared-https", true},
	} {
		flow := firewall.Flow{Direction: firewall.Incoming, Family: firewall.IPv4, Transport: tc.transport, Port: tc.port}
		line, err := OpenWebUFW(tc.component, id, flow, [32]byte{1}, firewall.UFWActive, tc.scope)
		if (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc, err)
		}
		if tc.valid && (!strings.Contains(line, "/"+string(tc.component)+"/") || !strings.Contains(line, tc.scope)) {
			t.Errorf("wrong procedure or scope for %+v", tc)
		}
	}
}
