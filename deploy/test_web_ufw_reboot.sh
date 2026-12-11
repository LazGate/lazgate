#!/bin/bash
# Run both phases via SSH inside the disposable QEMU guest with this cloud-init
# instance ID. Install ufw, nftables, awg, awg-quick, a working AmneziaWG
# kernel or userspace driver, the fixture assets and installer beforehand.
set -euo pipefail
test "$(systemd-detect-virt)" = qemu
test "$(cat /var/lib/cloud/data/instance-id)" = lazgate-ufw-reboot
state=/var/lib/lazgate-installer
binary=$state/lazgate-installer
fixture=/root/ufw-reboot-test
case "${1:-}" in
arm)
    test "$(/usr/sbin/ufw status)" = 'Status: inactive'
    test ! -e "$state/ufw.json"
    install -d -m 700 "$fixture"
    # A persistent fixture serves the panel health URL through both boots.
    install -d /opt/lazgate
    echo native-v1 >/opt/lazgate/.lazgate-installation
    echo healthy >"$fixture/healthz"
    cat >/etc/systemd/system/lazgate.service <<'UNIT'
[Service]
WorkingDirectory=/root/ufw-reboot-test
ExecStart=/usr/bin/python3 -m http.server 8088 --bind 127.0.0.1
[Install]
WantedBy=multi-user.target
UNIT
    systemctl daemon-reload
    systemctl enable --now lazgate.service
    install -d -m700 /etc/amnezia/amneziawg
    conf=/etc/amnezia/amneziawg/awg0.conf
    test ! -e "$conf"
    umask 077
    cat >"$conf" <<CONF
[Interface]
PrivateKey = $(awg genkey)
ListenPort = 51515
Address = 10.77.0.1/24
PostUp = iptables -I INPUT -p udp --dport 51515 -m comment --comment lazgate-awg -j ACCEPT; iptables -I FORWARD -i awg0 -s 10.77.0.0/24 -m comment --comment lazgate-awg -j ACCEPT; ip6tables -I INPUT -p udp --dport 51515 -m comment --comment lazgate-awg -j ACCEPT
CONF
    cat >/etc/systemd/system/awg-quick@awg0.service <<'UNIT'
[Unit]
After=ufw.service network-online.target
Wants=network-online.target
[Service]
Type=oneshot
RemainAfterExit=true
ExecStart=/usr/local/bin/awg-quick up /etc/amnezia/amneziawg/awg0.conf
ExecStartPost=/bin/sh -ec 'if test -f /etc/lazgate-amnezia-ufw; then iptables -A INPUT -p tcp --dport 18445 -m comment --comment fixture-foreign -j DROP; iptables -S > /root/ufw-reboot-test/boot-filters; fi'
[Install]
WantedBy=multi-user.target
UNIT
    systemctl daemon-reload
    systemctl enable --now awg-quick@awg0.service
    test "$(awg show awg0 listen-port)" = 51515
    # Exercise both public listener families even on an IPv4-only QEMU uplink.
    ip -6 addr add 2001:db8:77::1/128 dev lo
    cd /root/fixture-assets
    python3 - <<'OWNER'
from ufw_activation import life
import uuid
identity=str(uuid.uuid4())
with life.locked():
    life.save(dict(schema=1,components={'amnezia':dict(origin='lazgate',phase='installed',versions={},installation_id=identity)}))
    life.atomic(life.OWNERS+'/lazgate-amnezia-agent',identity.encode())
OWNER
    sha256sum "$conf" >"$fixture/awg-config"
    # Preserve a pre-existing, unrelated rule and both families' base policies.
    # Existing listener permissions keep this reboot test focused on the
    # SSH and awg0 route changes, even under software CPU emulation.
    for service in 80/tcp 443/tcp 9443/tcp 51515/udp; do ufw allow "$service"; done
    ufw allow from 192.0.2.211 to any port 18444 proto tcp
    sha256sum /etc/default/ufw /etc/ufw/{ufw.conf,user.rules,user6.rules} >"$fixture/hashes"
    iptables -S >"$fixture/kernel4"
    ip6tables -S >"$fixture/kernel6"
    cat /proc/sys/kernel/random/boot_id >"$fixture/boot"
    ssh-keygen -q -t ed25519 -N '' -f "$fixture/key"
    "$binary" -mode ufw-register -user root -connection "$SSH_CONNECTION" -public "$(cut -d' ' -f1,2 "$fixture/key.pub")"
    python3 -c 'import json,sys;from ufw_activation import check_host;print(json.dumps(check_host(sys.argv[1])))' "$SSH_CONNECTION" >"$fixture/plan"
    op=$(cat /proc/sys/kernel/random/uuid)
    python3 - "$op" "$fixture/plan" "$state/state.json" <<'PY'
import json, os, sys
op, plan, path = sys.argv[1:]
with open(path, 'x', opener=lambda p, f: os.open(p, f, 0o600)) as f:
    json.dump(dict(id=op,config=dict(enable_ufw=True),ufw_selection=dict(mode='inactive',plan=json.load(open(plan)))), f)
PY
    python3 /root/fixture-assets/ufw_activation.py start "$op"
    test "$(ufw status | head -1)" = 'Status: active'
    python3 -c "import json; assert json.load(open('$state/ufw.json'))['phase'] == 'waiting'"
    test -s /etc/lazgate-amnezia-ufw
    grep -q 'PostUp = : lazgate-ufw-' "$conf"
    sync
    systemctl reboot
    ;;
verify)
    test "$(cat /proc/sys/kernel/random/boot_id)" != "$(cat "$fixture/boot")"
    for ((i=0;i<180;i++)); do
        if python3 -c "import json,sys; sys.exit(json.load(open('$state/ufw.json'))['phase']!='rolled_back')"; then break; fi
        sleep 1
    done
    python3 -c "import json; s=json.load(open('$state/ufw.json')); assert (s['phase'],s['reason'])==('rolled_back','ssh_timeout')"
    test "$(ufw status)" = 'Status: inactive'
    test -s "$fixture/boot-filters"
    if grep -q 'lazgate-awg' "$fixture/boot-filters"; then echo 'fixture did not reproduce missing rules' >&2; exit 1; fi
    test ! -e /etc/lazgate-amnezia-ufw
    sha256sum -c "$fixture/awg-config"
    test "$(awg show awg0 listen-port)" = 51515
    sha256sum -c "$fixture/hashes"
    iptables -C INPUT -p tcp --dport 18445 -m comment --comment fixture-foreign -j DROP
    diff "$fixture/kernel4" <(iptables -S | grep -v 'fixture-foreign')
    diff "$fixture/kernel6" <(ip6tables -S)
    systemctl is-active --quiet lazgate.service
    test "$(curl -fsS http://127.0.0.1:8088/healthz)" = healthy
    test "$(cat /opt/lazgate/.lazgate-installation)" = native-v1
    grep -Fx 'ENABLED=no' /etc/ufw/ufw.conf
    echo 'PASS: reboot restored awg0 configuration and both families of rules, preserved the foreign rule, and retained SSH'
    ;;
*) exit 2 ;;
esac
