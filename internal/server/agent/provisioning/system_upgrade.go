package provisioning

import (
	"encoding/base64"
	"fmt"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
)

// UpgradeScript installs an operation-owned service. Its state survives SSH and
// control-plane restarts; it resumes on boot only after a requested reboot.
func UpgradeScript(id util.UUID) string {
	if id.IsZero() {
		panic("missing upgrade operation identity")
	}
	name := "lazgate-upgrade-" + id.String()
	dir := "/var/lib/lazgate-provisioning/" + id.String()
	body := upgradeJob(name, dir)
	unit := `[Unit]
Description=LazGate system package upgrade
After=network-online.target
Wants=network-online.target
[Service]
Type=oneshot
ExecStart=/bin/sh ` + dir + `/run.sh
TimeoutStartSec=2h
[Install]
WantedBy=multi-user.target
`
	return fmt.Sprintf(`set -eu
umask 077
install -d -m 700 /var/lib/lazgate-provisioning
if ! test -d %[1]s; then
 mkdir -p %[1]s.next
 printf '%%s' %[2]s | base64 -d >%[1]s.next/run.sh
 printf '%%s' %[3]s | base64 -d >/etc/systemd/system/%[4]s.service
 chmod 600 %[1]s.next/run.sh
 mv %[1]s.next %[1]s
 chmod 644 /etc/systemd/system/%[4]s.service
fi
systemctl daemon-reload
if test -f %[1]s/cancelled; then
 echo CANCELLED
elif test -f %[1]s/failed; then
 echo FAILED
 cat %[1]s/failed
 tail -c 6000 %[1]s/output.log 2>/dev/null || true
elif test -f %[1]s/done; then
 echo DONE
 tail -c 6000 %[1]s/output.log 2>/dev/null || true
elif systemctl is-failed --quiet %[4]s.service; then
 echo FAILED
 echo 'System upgrade service failed; inspect its journal before retrying'
elif test -f %[1]s/reboot-boot; then
 if test "$(cat /proc/sys/kernel/random/boot_id)" != "$(cat %[1]s/reboot-boot)"; then
  systemctl start --no-block %[4]s.service
  echo REBOOT
 else
  echo REBOOT
 fi
else
 systemctl enable %[4]s.service
 systemctl start --no-block %[4]s.service
 echo RUNNING
fi
`, util.ShellQuote(dir), util.ShellQuote(base64.StdEncoding.EncodeToString([]byte(body))), util.ShellQuote(base64.StdEncoding.EncodeToString([]byte(unit))), name)
}

func upgradeJob(name, dir string) string {
	return `#!/bin/sh
` + uninstall.HostLockScript + `set -eu
umask 077
cd ` + dir + `
exec 9>lock
flock -n 9 || exit 0
test ! -f done || exit 0
test ! -f failed || exit 1
finish() { code=$?; if test "$code" != 0; then printf '%s\n' "$code" >failed.next; mv failed.next failed; fi; }
trap finish EXIT
exec >>output.log 2>&1
cancelled() { if test -f cancel-request; then touch cancelled; systemctl disable ` + name + `.service; exit 0; fi; }
cancelled
export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l LC_ALL=C
boot=$(cat /proc/sys/kernel/random/boot_id)
if test -f reboot-boot; then
 test "$boot" != "$(cat reboot-boot)" || { echo 'Requested reboot has not completed'; exit 1; }
 expected=$(cat reboot-kernel)
 test -z "$expected" || test "$(uname -r)" = "$expected" || { echo 'Server did not boot the expected installed kernel'; exit 1; }
 rm reboot-boot reboot-kernel
fi
round=0
if test -f round; then round=$(cat round); fi
while test "$round" -lt 3; do
 cancelled
 round=$((round + 1))
 printf '%s\n' "$round" >round.next; mv round.next round
 echo "System package upgrade: round $round, running kernel $(uname -r)"
 ` + RefreshPackageIndex + `
 cancelled
 apt-get -o DPkg::Lock::Timeout=300 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold upgrade -y --with-new-pkgs
 audit=$(dpkg --audit)
 test -z "$audit" || { printf '%s\n' "$audit"; exit 1; }
 cancelled
 expected=$(find /boot -maxdepth 1 -name 'vmlinuz-*' -type f -printf '%f\n' | sed 's/^vmlinuz-//' | sort -V | tail -n 1)
 if test -n "$expected" && ! dpkg --compare-versions "$expected" gt "$(uname -r)"; then expected=$(uname -r); fi
 if test -f /var/run/reboot-required || { test -n "$expected" && test "$expected" != "$(uname -r)"; }; then
  test "$round" -lt 3 || { echo 'Reboot/update cycle limit reached'; exit 1; }
  ` + verifyAmneziaBeforeReboot + `
  printf '%s\n' "$expected" >reboot-kernel
  printf '%s\n' "$boot" >reboot-boot.next; mv reboot-boot.next reboot-boot
  sync
  # A planned shutdown must not turn a TERM signal into a failed upgrade.
  trap - EXIT
  if systemctl reboot --no-block; then exit 0; else
   code=$?; printf '%s\n' "$code" >failed.next; mv failed.next failed; exit "$code"
  fi
 fi
 apt-get -s upgrade --with-new-pkgs >simulation
 if grep -q '^Inst ' simulation; then continue; fi
 # Held/phased packages are reported, not forced or treated as an endless retry.
 apt-mark showhold
 printf 'Kernel: %s\n' "$(uname -r)"
 systemctl disable ` + name + `.service
 touch done
 exit 0
done
echo 'System package upgrade did not converge after three rounds'
exit 1
`
}

// Cancellation never kills dpkg. The remote job stops at the next safe boundary.
func CancelUpgradeScript(id util.UUID) string {
	dir := "/var/lib/lazgate-provisioning/" + id.String()
	return "set -eu\nif test -d " + util.ShellQuote(dir) + "; then touch " + util.ShellQuote(dir+"/cancel-request") + "; fi\nif systemctl is-active --quiet lazgate-upgrade-" + id.String() + ".service || systemctl show -p ActiveState --value lazgate-upgrade-" + id.String() + ".service 2>/dev/null | grep -qx activating; then echo RUNNING; else echo STOPPED; fi\n"
}

func ResetUpgradeScript(id util.UUID) string {
	dir := util.ShellQuote("/var/lib/lazgate-provisioning/" + id.String())
	return `set -eu
if test -d ` + dir + `; then
 exec 8>` + dir + `/lock
 flock -n 8 || { echo 'Upgrade is still running' >&2; exit 1; }
 audit=$(dpkg --audit)
 test -z "$audit" || { printf '%s\n' "$audit"; exit 1; }
 rm -f ` + dir + `/failed ` + dir + `/cancel-request ` + dir + `/cancelled ` + dir + `/round
 systemctl reset-failed lazgate-upgrade-` + id.String() + `.service || true
 flock -u 8
fi
`
}
