package provisioning

// SystemUpgradeStage is used only with explicit consent. Reboot intent is
// durable; a new boot alone is never accepted as successful package work.
func SystemUpgradeStage() Stage {
	return Stage{ID: "system", Version: 1, Actions: []StageAction{{ID: "upgrade", Recover: PackageRecovery, Verify: `test -f upgrade-confirmed
test ! -f reboot-boot
audit=$(dpkg --audit); test -z "$audit"
apt-get check
`, Run: PackageRecovery + `
if test -f retry && { test ! -f upgrade-retry || ! cmp -s retry upgrade-retry; }; then
 cp retry upgrade-retry.next; mv upgrade-retry.next upgrade-retry
 echo 0 >round.next; mv round.next round
fi
boot=$(cat /proc/sys/kernel/random/boot_id)
if test -f reboot-boot; then
 test "$boot" != "$(cat reboot-boot)" || { echo 'Waiting for requested reboot'; exit 75; }
 echo 'Server rebooted; checking installed kernel and package state'
 expected=$(cat reboot-kernel)
 test -z "$expected" || test "$(uname -r)" = "$expected" || { echo 'Expected kernel did not boot; intervention required'; exit 78; }
 rm reboot-boot reboot-kernel
fi
round=0; if test -f round; then round=$(cat round); fi
while test "$round" -lt 3; do
 test ! -f cancel-request || exit 75
 round=$((round + 1)); echo "$round" >round.next; mv round.next round
 ` + RefreshPackageIndex + `
 apt-get -o DPkg::Lock::Timeout=300 -o Dpkg::Options::=--force-confdef -o Dpkg::Options::=--force-confold --no-remove upgrade -y --with-new-pkgs
 audit=$(dpkg --audit); test -z "$audit" || { printf '%s\n' "$audit"; exit 78; }
 test ! -f cancel-request || exit 75
 expected=$(find /boot -maxdepth 1 -name 'vmlinuz-*' -type f -printf '%f\n' | sed 's/^vmlinuz-//' | sort -V | tail -n 1)
 if test -n "$expected" && ! dpkg --compare-versions "$expected" gt "$(uname -r)"; then expected=$(uname -r); fi
 if test -f /var/run/reboot-required || { test -n "$expected" && test "$expected" != "$(uname -r)"; }; then
  test "$round" -lt 3 || { echo 'Reboot cycle limit reached'; exit 78; }
  ` + verifyAmneziaBeforeReboot + `
  printf '%s\n' "$expected" >reboot-kernel.next; mv reboot-kernel.next reboot-kernel
  printf '%s\n' "$boot" >reboot-boot.next; mv reboot-boot.next reboot-boot
  sync
  if ! systemctl reboot --no-block; then rm -f reboot-boot reboot-kernel; echo 'Reboot request failed'; exit 1; fi
  exit 75
 fi
 apt-get -s upgrade --with-new-pkgs >simulation
 if grep -q '^Inst ' simulation; then continue; fi
 apt-mark showhold
 touch upgrade-confirmed
 exit 0
done
echo 'System upgrade did not converge; intervention required'; exit 78
`}}}
}

// The target kernel cannot be loaded before reboot. Check its installed DKMS
// record and the ABI of the module that modprobe would select for that kernel.
const verifyAmneziaBeforeReboot = `if test -d /sys/module/amneziawg || dpkg-query -W -f='${db:Status-Status}' amneziawg-dkms 2>/dev/null | grep -qx installed; then
 target_kernel=$expected
 test -n "$target_kernel" || { echo "AmneziaWG: cannot determine the next kernel; reboot cancelled" >&2; exit 78; }
 status=$(dkms status -m amneziawg -k "$target_kernel") || { echo "AmneziaWG: cannot check DKMS for $target_kernel; reboot cancelled" >&2; exit 78; }
 if ! printf '%s\n' "$status" | grep -Eq ': installed$'; then
  echo "AmneziaWG: DKMS module not installed for $target_kernel (status: ${status:-missing}); reboot cancelled" >&2
  exit 78
 fi
 abi=$(modinfo -k "$target_kernel" -F vermagic amneziawg) || { echo "AmneziaWG: cannot read module for $target_kernel; reboot cancelled" >&2; exit 78; }
 if test "${abi%% *}" != "$target_kernel"; then
  echo "AmneziaWG: module ABI '$abi' does not match $target_kernel; reboot cancelled" >&2
  exit 78
 fi
fi`
