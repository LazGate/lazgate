package provisioning

import (
	"laz/internal/common/util"
	"strings"
)

// PackageRecovery waits for foreign package work without deleting locks or
// killing processes. dpkg itself remains authoritative for locking. Unknown
// DKMS postinst prerequisites require an adapter rather than blind configure -a.
const PackageWait = `export DEBIAN_FRONTEND=noninteractive NEEDRESTART_MODE=l LC_ALL=C
waited=0
while :; do
 busy=0
 for comm in /proc/[0-9]*/comm; do
  test -r "$comm" || continue
  read -r process <"$comm" || continue
  case "$process" in
   unattended-upgr)
    # Ubuntu keeps a shutdown waiter alive even when no upgrade is running.
    # The actual upgrade worker still counts as a package transaction.
    case "$(tr '\000' ' ' <"${comm%/comm}/cmdline" 2>/dev/null || true)" in
     '/usr/bin/python3 /usr/share/unattended-upgrades/unattended-upgrade-shutdown --wait-for-signal ') continue;;
    esac
    busy=1;;
   apt|apt-get|dpkg) busy=1;;
  esac
 done
 test "$busy" = 1 || break
 test "$waited" -lt 300 || { echo 'Package manager is busy; bounded wait exceeded'; exit 75; }
 echo 'Waiting for another package transaction'
 sleep 5; waited=$((waited + 5))
done
`

const PackageRecovery = PackageWait + `audit=$(dpkg --audit) || { echo 'Cannot read package database; intervention required'; exit 78; }
if test -n "$audit"; then
 echo 'Recovering interrupted package configuration'
 dpkg-query -W -f='${binary:Package} ${db:Status-Status}\n' >package-states
 while read -r package status; do
  case "$status" in unpacked|half-configured|half-installed|triggers-awaited|triggers-pending)
   hook=/var/lib/lazgate-provisioning/package-recovery/$package
   if test -f "$hook"; then /bin/sh "$hook"; else
    case "$package" in *-dkms|*-dkms:*) echo "Missing recovery adapter for $package; intervention required"; exit 78;; esac
   fi
   ;;
  esac
 done <package-states
 # Configure first; if dependencies prevent it, only a non-removing repair is permitted.
 if ! dpkg --configure -a; then
  apt-get -s -f install >repair-plan
  cat repair-plan
  if grep -q '^Remv ' repair-plan; then echo 'Dependency repair would remove packages; intervention required'; exit 78; fi
  apt-get -o DPkg::Lock::Timeout=300 --no-remove -f install -y
  dpkg --configure -a
 fi
 audit=$(dpkg --audit)
 test -z "$audit" || { printf '%s\n' "$audit"; exit 78; }
fi
apt-get -o DPkg::Lock::Timeout=300 check
`

func DependencyStage(deps []Dependency) Stage {
	var args, verify strings.Builder
	args.WriteString("packages=''\n")
	verify.WriteString("test -f dependencies-installed\ntest \"$(cat dependency-kernel)\" = \"$(uname -r)\"\n")
	for _, d := range deps {
		p := util.ShellQuote(d.Package)
		if d.Package == RunningKernelHeaders {
			p = "\"linux-headers-$(uname -r)\""
		}
		args.WriteString("package=" + p + "\npackages=\"$packages $package\"\n")
		verify.WriteString("dpkg-query -W -f='${Status}' " + p + " | grep -qx 'install ok installed'\n")
		for _, cmd := range d.Commands {
			verify.WriteString("command -v " + util.ShellQuote(cmd) + " >/dev/null\n")
			if cmd == "python3" {
				verify.WriteString(VerifyPythonRuntime + "\n")
			}
		}
	}
	return Stage{KernelBound: true, ID: "dependencies", Version: 1, Actions: []StageAction{{ID: "packages", Run: PackageRecovery + "\n" + RefreshPackageIndex + "\n" + args.String() + `
if test -n "$packages"; then
 apt-get -o DPkg::Lock::Timeout=300 --no-remove install -y --no-install-recommends $packages
fi
uname -r >dependency-kernel.next; mv dependency-kernel.next dependency-kernel
touch dependencies-installed
`, Verify: verify.String(), Recover: PackageRecovery}}}
}
