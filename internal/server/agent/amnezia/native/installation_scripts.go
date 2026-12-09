package native

import (
	"fmt"
	agentprovisioning "laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"strings"
)

func awgPrepareScript() string {
	return `set -eu
sudo -n install -d -m 700 /var/lib/lazgate-amnezia-agent/provision
sudo -n sh -s 1>&2 <<'AWG_PREPARE'
set -eu
umask 077
cd /var/lib/lazgate-amnezia-agent/provision
dpkg --compare-versions "$(uname -r | cut -d- -f1)" ge 6.7 || { echo UNSUPPORTED_KERNEL >&2; exit 1; }
` + preserveRouterAdvertisements + `
modprobe ip_set_hash_net
modprobe xt_set
` + awgSelectPlatformScript() + `
fetch() {
 curl --proto '=https' --proto-redir '=https' --tlsv1.2 -fsSL --retry 2 --max-time 120 "$1" -o "$2.tmp" || { rc=$?; echo INSTALLER_DOWNLOAD_FAILED >&2; return "$rc"; }
 printf '%s  %s\n' "$3" "$2.tmp" | sha256sum -c - >/dev/null || { rc=$?; echo INSTALLER_CHECKSUM_FAILED >&2; return "$rc"; }
 chmod 600 "$2.tmp"
 mv "$2.tmp" "$2"
}
fetch "$dkms_url" dkms.deb "$dkms_sha256"
fetch "$tools_url" tools.deb "$tools_sha256"
# Separately licensed kernel-module source, never executed as a script.
fetch https://raw.githubusercontent.com/amnezia-vpn/amneziawg-linux-kernel-module/62189503fa51bc049d826e226fdb49ee683f53f2/src/compat/compat.h compat.h 8d47a358b4df0b2187788ce6f88ad63128218de1be22c78b263ef3e5d770c26b
AWG_PREPARE
cat /proc/sys/kernel/random/boot_id`
}

func awgLaunchScript(s InterfaceOptions) string {
	pool, err := ParseSubnet(s.Subnet)
	if err != nil {
		return "echo 'Invalid AWG subnet' >&2; exit 1"
	}
	command := fmt.Sprintf(`#!/bin/sh
`+strings.ReplaceAll(uninstall.HostLockScript+uninstall.PrepareScript(uninstall.AmneziaModule)+uninstall.PrepareScript(uninstall.AmneziaTools), "%", "%%")+`set -eu
umask 077
cd /var/lib/lazgate-amnezia-agent/provision
exec 9>install.lock
flock -n 9 || exit 0
if test -f exit-code && test "$(cat exit-code)" = 0; then exit 0; fi
rm -f exit-code
printf 'native-1\n' >native-installer
finish() { rc=$?; printf '%%s\n' "$rc" >exit-code.tmp; mv exit-code.tmp exit-code; }
trap finish EXIT
exec >installer.log 2>&1
export DEBIAN_FRONTEND=noninteractive
%s
apt-get install --no-install-recommends -y ./tools.deb
for headers in /usr/src/linux-headers-*/include/generated/compile.h; do
 test -f "$headers" || continue
 compiler=$(sed -n 's/.*gcc-\([0-9][0-9]*\).*/gcc-\1/p' "$headers" | head -n 1)
 if test -n "$compiler" && ! command -v "$compiler" >/dev/null; then apt-get install --no-install-recommends -y "$compiler"; fi
done
# Correct known source before DKMS postinst; future DKMS rebuilds use this source.
dpkg --unpack dkms.deb
src=/usr/src/amneziawg-1.0.0/compat/compat.h
test -f "$src" && test ! -L "$src"
hash=$(sha256sum "$src" | cut -d' ' -f1)
case "$hash" in
 b782a60011234c9de74a7db5966a4a83234f82b0099ff568049e9a5f17a40e83) install -m 644 compat.h "$src";;
 8d47a358b4df0b2187788ce6f88ad63128218de1be22c78b263ef3e5d770c26b) ;;
 *) echo 'Unrecognized AmneziaWG module source; refusing compatibility modification' >&2; exit 1;;
esac
dpkg --configure amneziawg-dkms
dkms autoinstall -k "$(uname -r)"
modprobe amneziawg
awg --version | grep -F v3.1.
install -d -m 700 /etc/amnezia/amneziawg
conf=/etc/amnezia/amneziawg/awg0.conf
if ! test -e "$conf"; then
 private=$(awg genkey)
 header=$(awg genkey)
 cat > "$conf.next" <<CONF
[Interface]
PrivateKey = $private
HeaderProtectionKey = $header
Address = %s/%d
ListenPort = %d
MTU = 1376
Jc = 4
Jmin = 40
Jmax = 70
S1 = 15
S2 = 15
S3 = 12
S4 = 12
H1 = 1
H2 = 2
H3 = 3
H4 = 4
ContentPaddingAddition = 32-128
CONF
 chmod 600 "$conf.next"
 ln "$conf.next" "$conf"
 rm "$conf.next"
fi
printf 'net.ipv4.ip_forward = 1\n' > /etc/sysctl.d/98-lazgate-awg-forwarding.conf
sysctl -p /etc/sysctl.d/98-lazgate-awg-forwarding.conf
`, agentprovisioning.RefreshPackageIndex, pool.Server.String(), pool.Network.Bits(), s.ListenPort)
	if s.Configuration != nil {
		raw, err := InitialConfiguration(*s.Configuration)
		if err != nil {
			return "echo 'Invalid AWG configuration' >&2; exit 1"
		}
		start := strings.Index(command, " private=$(awg genkey)")
		end := strings.Index(command[start:], " chmod 600 ") + start
		command = command[:start] + " cat > \"$conf.next\" <<'LAZGATE_CONFIG'\n" + raw + "LAZGATE_CONFIG\n" + command[end:]
	}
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
if test -f /root/awg/setup_state && ! test -f /var/lib/lazgate-amnezia-agent/provision/native-installer; then
 test "$(cat /root/awg/setup_state)" = 99
fi
test -s "$conf"
AWG_COMMAND`

const preserveRouterAdvertisements = `# Preserve uplink router advertisements before enabling forwarding.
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
`
