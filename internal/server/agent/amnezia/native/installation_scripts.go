package native

import (
	"fmt"

	agentprovisioning "laz/internal/server/agent/provisioning"
)

func awgPrepareScript() string {
	return `set -eu
sudo -n install -d -m 700 /var/lib/lazgate-amnezia-agent/provision
sudo -n sh -s 1>&2 <<'AWG_PREPARE'
set -eu
umask 077
cd /var/lib/lazgate-amnezia-agent/provision
# The upstream installer enables forwarding even without an IPv6 tunnel.
# Preserve uplink router advertisements across that change and its reboots.
if [ -d /proc/sys/net/ipv6/conf ]; then
 : > /etc/sysctl.d/98-lazgate-awg-ipv6-ra.conf
 for f in /proc/sys/net/ipv6/conf/*/accept_ra; do
  iface=${f%/accept_ra}; iface=${iface##*/}
  case "$iface" in all|default|lo|awg*) continue;; esac
  if [ "$(cat "$f")" = 2 ] || { [ "$(cat "$f")" = 1 ] && [ "$(cat "${f%/accept_ra}/forwarding")" = 0 ]; }; then
   printf 'net.ipv6.conf.%s.accept_ra = 2\n' "$iface" >> /etc/sysctl.d/98-lazgate-awg-ipv6-ra.conf
   printf 2 > "$f"
  fi
 done
fi
apt-get update
DEBIAN_FRONTEND=noninteractive apt-get install -y ipset
modprobe ip_set_hash_net
modprobe xt_set
` + awgSelectPlatformScript() + `
fetch() {
 curl --proto '=https' --tlsv1.2 -fsSL --retry 2 --max-time 120 "$1" -o "$2.tmp"
 printf '%s  %s\n' "$3" "$2.tmp" | sha256sum -c - >/dev/null
 chmod 700 "$2.tmp"
 mv "$2.tmp" "$2"
}
fetch https://github.com/bivlked/amneziawg-installer/releases/download/v6.1.1/install_amneziawg.sh installer.sh e0024185e686b1b8292ea96cbf5d315ef4cadb1ed29bb46ff1aff41dbd7604d2
fetch https://github.com/bivlked/amneziawg-installer/releases/download/v6.1.1/awg_common.sh awg_common.sh 87e835bb4fc350a75de809f25d7bb7134a003b4f73f669714f8a53e9fd8ded5d
fetch https://github.com/bivlked/amneziawg-installer/releases/download/v6.1.1/manage_amneziawg.sh manage_amneziawg.sh 5cf1692e1c67ea0fe2fd585defc6b80aabe83b5bff7e5915981dfd002ea18eb1
fetch "$dkms_url" dkms.deb "$dkms_sha256"
fetch "$tools_url" tools.deb "$tools_sha256"
# Let the audited installer configure DKMS and apply its kernel compatibility
# fixes. Staging the verified archive must not execute package postinst scripts.
install -d -m 755 /var/cache/apt/archives
install -m 644 dkms.deb "/var/cache/apt/archives/amneziawg-dkms_${dkms_version}_all.deb"
cat > /etc/apt/preferences.d/lazgate-awg <<PIN
Package: amneziawg-tools amneziawg
Pin: version $tools_version
Pin-Priority: 1001

Package: amneziawg-dkms
Pin: version $dkms_version
Pin-Priority: 1001

Package: amneziawg-tools amneziawg-dkms amneziawg
Pin: version *
Pin-Priority: -1
PIN
AWG_PREPARE
cat /proc/sys/kernel/random/boot_id`
}

func awgLaunchScript(s InterfaceOptions) string {
	command := fmt.Sprintf(`#!/bin/sh
set -eu
umask 077
cd /var/lib/lazgate-amnezia-agent/provision
exec 9>/var/lib/lazgate-amnezia-agent/provision/install.lock
flock -n 9 || exit 0
rm -f exit-code
set +e
export DEBIAN_FRONTEND=noninteractive
apt-get update >packages.log 2>&1 && apt-get install --no-install-recommends -y ./tools.deb >>packages.log 2>&1
rc=$?
if [ "$rc" = 0 ]; then
 env -u AWG_BRANCH bash ./installer.sh --yes --protocol=3.1 --no-tweaks --allow-ipv6 --no-cps --port=%d --subnet=%s --server-name=%s >installer.log 2>&1
 rc=$?
fi
printf '%%s\n' "$rc" >exit-code.tmp
mv exit-code.tmp exit-code
exit "$rc"
`, s.ListenPort, agentprovisioning.ShellQuote(s.Subnet), agentprovisioning.ShellQuote(s.NodeName))
	return "set -eu\n" + `if sudo -n systemctl is-active --quiet lazgate-amnezia-agent-install.service; then exit 0; fi
sudo -n tee /var/lib/lazgate-amnezia-agent/provision/run.sh >/dev/null <<'AWG_RUN'
` + command + `AWG_RUN
sudo -n chmod 700 /var/lib/lazgate-amnezia-agent/provision/run.sh
sudo -n systemctl reset-failed lazgate-amnezia-agent-install.service 2>/dev/null || true
sudo -n systemd-run --unit=lazgate-amnezia-agent-install --collect /bin/sh /var/lib/lazgate-amnezia-agent/provision/run.sh`
}

const verifyInstallerScript = `set -eu
sudo -n sh -s <<'AWG_COMMAND'
set -eu
umask 077
conf=/etc/amnezia/amneziawg/awg0.conf
test "$(cat /var/lib/lazgate-amnezia-agent/provision/exit-code)" = 0
if test -f /root/awg/setup_state; then
 test "$(cat /root/awg/setup_state)" = 99
fi
test -s "$conf"

AWG_COMMAND`
