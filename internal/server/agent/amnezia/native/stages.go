package native

import (
	"context"
	"fmt"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
	"strings"
)

// The original DEB maintainer scripts remain intact. common.postinst removes a
// prior DKMS registration, then imports the standard tarball if shipped by the
// package. Packaging the verified build this way avoids a second compilation.
func ModuleStages(work string) []provisioning.Stage {
	cd := "install -d -m 700 " + util.ShellQuote(work) + "\ncd " + util.ShellQuote(work) + "\n"
	selectPlatform := awgSelectPlatformScript()
	fetch := `fetch() {
 curl --proto '=https' --proto-redir '=https' --tlsv1.2 -fsSL --retry 2 --max-time 120 "$1" -o "$2.next" || { rc=$?; echo INSTALLER_DOWNLOAD_FAILED >&2; return "$rc"; }
 printf '%s  %s\n' "$3" "$2.next" | sha256sum -c - || { rc=$?; echo INSTALLER_CHECKSUM_FAILED >&2; return "$rc"; }
 mv "$2.next" "$2"
}
`
	sources := cd + selectPlatform + fetch + `
dpkg --compare-versions "$(uname -r | cut -d- -f1)" ge 6.7 || { echo UNSUPPORTED_KERNEL; exit 78; }
fetch "$dkms_url" dkms.deb "$dkms_sha256"
fetch "$tools_url" tools.deb "$tools_sha256"
fetch https://raw.githubusercontent.com/amnezia-vpn/amneziawg-linux-kernel-module/62189503fa51bc049d826e226fdb49ee683f53f2/src/compat/compat.h compat.h 8d47a358b4df0b2187788ce6f88ad63128218de1be22c78b263ef3e5d770c26b
rm -rf package.next
dpkg-deb -R dkms.deb package.next
test "$(dpkg-deb -f dkms.deb Version)" = "$dkms_version"
src=package.next/usr/src/amneziawg-1.0.0
printf '%s  %s\n' b782a60011234c9de74a7db5966a4a83234f82b0099ff568049e9a5f17a40e83 "$src/compat/compat.h" | sha256sum -c -
install -m 644 compat.h "$src/compat/compat.h"
# Record the entire source, not merely the compatibility header.
(cd "$src"; find . -type f -print0 | sort -z | xargs -0 sha256sum) >sources.sha256.next
` + publishModuleSources(work) + `
mv sources.sha256.next sources.sha256
rm -rf package
mv package.next package
if ! dkms status -m amneziawg -v 1.0.0 | grep -q '^amneziawg'; then dkms add -m amneziawg -v 1.0.0; fi
uname -r >kernel.next; mv kernel.next kernel
uname -m >architecture.next; mv architecture.next architecture
`
	verifySource := cd + `test -f sources.sha256
test "$(find /usr/src/amneziawg-1.0.0 -type f | wc -l)" = "$(wc -l <sources.sha256)"
test -z "$(find /usr/src/amneziawg-1.0.0 -type l -print)"
test "$(cat kernel)" = "$(uname -r)"
test "$(cat architecture)" = "$(uname -m)"
(cd /usr/src/amneziawg-1.0.0; sha256sum -c "` + work + `/sources.sha256")
dkms status -m amneziawg -v 1.0.0 | grep -q '^amneziawg'
`
	// Build every installed kernel with headers: this covers common.postinst's
	// current/newest and autoinstall_all_kernels cases without changing hooks.
	kernels := currentModuleKernels + `printf '%s\n' "$current_kernels" >kernels.next
mv kernels.next kernels
`
	compiler := cd + provisioning.PackageRecovery + "\n" + provisioning.RefreshPackageIndex + `
for headers in /usr/src/linux-headers-*/include/generated/compile.h; do
 test -f "$headers" || continue
 compiler=$(sed -n 's/.*gcc-\([0-9][0-9]*\).*/gcc-\1/p' "$headers" | head -n 1)
 if test -n "$compiler" && ! command -v "$compiler" >/dev/null; then
  apt-get -o DPkg::Lock::Timeout=300 --no-remove install --no-install-recommends -y "$compiler"
 fi
done
touch compilers-confirmed
`
	verifyCompiler := cd + `test -f compilers-confirmed
for headers in /usr/src/linux-headers-*/include/generated/compile.h; do
 test -f "$headers" || continue
 compiler=$(sed -n 's/.*gcc-\([0-9][0-9]*\).*/gcc-\1/p' "$headers" | head -n 1)
 test -z "$compiler" || command -v "$compiler" >/dev/null
done
`
	build := verifySource + kernels + `
while read -r kernel; do
 dkms build -m amneziawg -v 1.0.0 -k "$kernel"
 dkms status -m amneziawg -v 1.0.0 -k "$kernel" | grep -Eq ': (built|installed)'
 artifact=/var/lib/dkms/amneziawg/1.0.0/$kernel/$(uname -m)/module
 test -n "$(find "$artifact" -name 'amneziawg.ko*' -type f -size +0c -print)"
 for module in "$artifact"/amneziawg.ko*; do
  test -s "$module"
  modinfo -F vermagic "$module" | grep -F "$kernel "
 done
done <kernels
` + archiveAWGModules + `
(cd package/usr/share/amneziawg-dkms; sha256sum amneziawg-1.0.0.dkms.tar.gz >archive.sha256)
` + selectPlatform + `
sed -i "s/^Version: .*/Version: $dkms_version+lazgate1/" package/DEBIAN/control
(cd package; find usr -type f -print0 | sort -z | xargs -0 md5sum) >package/DEBIAN/md5sums
# Preserve the original lifecycle, with a precondition before it can build.
dpkg-deb -e dkms.deb original-control
cp original-control/postinst package/DEBIAN/postinst.upstream
cat >package/DEBIAN/postinst <<'GUARD'
#!/bin/sh
set -eu
if test "$1" = configure && test -f /var/lib/lazgate-provisioning/amnezia-install-active; then
 /bin/sh /var/lib/lazgate-provisioning/package-recovery/amneziawg-dkms
fi
GUARD
cat package/DEBIAN/postinst.upstream >>package/DEBIAN/postinst
rm package/DEBIAN/postinst.upstream
chmod 755 package/DEBIAN/postinst
dpkg-deb --build --root-owner-group package module.deb.next
mv module.deb.next module.deb
sha256sum module.deb >module.sha256.next; mv module.sha256.next module.sha256
cp kernels built-kernels.next
mv built-kernels.next built-kernels
`
	verifyBuild := verifySource + verifyModuleKernels + `test -s built-kernels
test -f module.sha256
sha256sum -c module.sha256
while read -r kernel; do
 dkms status -m amneziawg -v 1.0.0 -k "$kernel" | grep -Eq ': (built|installed)'
 artifact=/var/lib/dkms/amneziawg/1.0.0/$kernel/$(uname -m)/module
 test -n "$(find "$artifact" -name 'amneziawg.ko*' -type f -size +0c -print)"
 for module in "$artifact"/amneziawg.ko*; do
  test -s "$module"
  modinfo -F vermagic "$module" | grep -F "$kernel "
 done
done <built-kernels
`
	// No dpkg unpack until both preparation and compilation have completed.
	install := cd + selectPlatform + `
test -f module.sha256
sha256sum -c module.sha256
test "$(cat kernel)" = "$(uname -r)" || { echo 'Kernel changed: return to preparation/build'; exit 75; }
` + kernels + `
cmp -s kernels built-kernels || { echo 'Kernel inventory changed: return to build'; exit 75; }
` + provisioning.PackageRecovery + `
apt-get -o DPkg::Lock::Timeout=300 --no-remove install --no-install-recommends -y ./tools.deb
# The recovery adapter validates the archive before a package configure replay.
install -d -m 700 /var/lib/lazgate-provisioning/package-recovery
` + provisioning.InitialFile("/var/lib/lazgate-provisioning/package-recovery/amneziawg-dkms", `set -eu
cd /usr/share/amneziawg-dkms
sha256sum -c archive.sha256
printf '%s  %s\n' 8d47a358b4df0b2187788ce6f88ad63128218de1be22c78b263ef3e5d770c26b /usr/src/amneziawg-1.0.0/compat/compat.h | sha256sum -c -
# Reject a configure that would compile a missing kernel implicitly.
list=$(mktemp)
trap 'rm -f "$list"' EXIT
tar -tzf amneziawg-1.0.0.dkms.tar.gz >"$list"
for include in /lib/modules/*/build/include; do
 test -d "$include" || continue
 kernel=${include%/build/include}; kernel=${kernel##*/}
 grep -Fq "dkms_main_tree/$kernel/" "$list" || { echo "Missing prebuilt module for $kernel; return to build"; exit 78; }
done
`, "600", "root", "root") + `
# Keep the guard active across a crash; release it only after package verification.
touch /var/lib/lazgate-provisioning/amnezia-install-active
# Verify loaded archive inputs before the original postinst can install them.
apt-get -o DPkg::Lock::Timeout=300 --no-remove --reinstall install --no-install-recommends -y ./module.deb
rm /var/lib/lazgate-provisioning/amnezia-install-active
awg --version | grep -F v3.1.
`
	// A reboot may leave an older archive unpacked while the new kernel requires
	// the newly confirmed build. Re-unpack that exact local DEB before configure;
	// never let repair implicitly compile from an obsolete archive.
	recoverInstall := cd + selectPlatform + provisioning.PackageWait + `
status=$(dpkg-query -W -f='${db:Status-Status}' amneziawg-dkms 2>/dev/null || true)
case "$status" in unpacked|half-configured|half-installed|triggers-awaited|triggers-pending)
 test "$(dpkg-query -W -f='${Version}' amneziawg-dkms)" = "$dkms_version+lazgate1" || { echo 'Unknown interrupted module package version'; exit 78; }
 sha256sum -c module.sha256
 test "$(cat kernel)" = "$(uname -r)" || { echo 'Rebuild required for the running kernel'; exit 78; }
 dpkg --unpack module.deb
 ;;
esac
` + provisioning.PackageRecovery
	verifyInstall := cd + selectPlatform + verifyModuleKernels + `
test "$(cat kernel)" = "$(uname -r)"
test "$(dpkg-query -W -f='${Version}' amneziawg-dkms)" = "$dkms_version+lazgate1"
dpkg-query -W -f='${Status}' amneziawg-dkms | grep -qx 'install ok installed'
while read -r kernel; do
 dkms status -m amneziawg -v 1.0.0 -k "$kernel" | grep -q ': installed'
 test -n "$(modinfo -k "$kernel" -F filename amneziawg)"
done <built-kernels
awg --version | grep -F v3.1.
`
	// Compilation uses a private DKMS tree. Existing installed modules are neither
	// removed nor mistaken for this plan's output; postinst imports the archive.
	isolate := func(script string) string {
		script = strings.ReplaceAll(script, " /usr/src/amneziawg-1.0.0", " "+work+"/source/amneziawg-1.0.0")
		script = strings.ReplaceAll(script, "/var/lib/dkms/amneziawg/1.0.0", work+"/dkms/amneziawg/1.0.0")
		return strings.ReplaceAll(script, "dkms ", "dkms --dkmstree "+util.ShellQuote(work+"/dkms")+" --sourcetree "+util.ShellQuote(work+"/source")+" ")
	}
	sources = cd + "mkdir -p source dkms\n" + isolate(sources)
	verifySource = isolate(verifySource)
	build = isolate(build)
	verifyBuild = isolate(verifyBuild)
	stages := []provisioning.Stage{
		{ID: "compiler", Version: 1, KernelBound: true, Actions: []provisioning.StageAction{{ID: "compiler-packages", Run: compiler, Verify: verifyCompiler, Recover: provisioning.PackageRecovery}}},
		{ID: "prepare", Version: 1, KernelBound: true, Actions: []provisioning.StageAction{{ID: "sources", Run: sources, Verify: verifySource}}},
		{ID: "build", Version: 2, KernelBound: true, Actions: []provisioning.StageAction{{ID: "dkms-build", Run: build, Verify: verifyBuild}}},
		{ID: "install", Version: 1, KernelBound: true, Actions: []provisioning.StageAction{{ID: "module-and-tools", Run: install, Verify: verifyInstall, Recover: recoverInstall}, {ID: "release-package-guard", Run: "rm -f /var/lib/lazgate-provisioning/amnezia-install-active", Verify: "test ! -f /var/lib/lazgate-provisioning/amnezia-install-active"}}},
	}
	for n := range stages {
		stages[n].InputsProbe = `uname -r
uname -m
for include in /lib/modules/*/build/include; do test ! -d "$include" || printf '%s\n' "$include"; done
`
	}
	return stages
}

// DKMS 3.0.11 reuses readonly paths when mktarball receives multiple kernels.
// Export each kernel separately and keep the layout consumed by loadtarball.
const archiveAWGModules = `archive_dir=$(mktemp -d)
trap 'rm -rf "$archive_dir"' EXIT
arch=$(uname -m)
while read -r kernel; do
 dkms mktarball -m amneziawg -v 1.0.0 -k "$kernel" --archive "$archive_dir/kernel.tar.gz"
 tar -xzf "$archive_dir/kernel.tar.gz" -C "$archive_dir"
 artifact="$archive_dir/dkms_main_tree/$kernel/$arch/module"
 test -n "$(find "$artifact" -name 'amneziawg.ko*' -type f -size +0c -print)"
 rm "$archive_dir/kernel.tar.gz"
done <kernels
mkdir -p package/usr/share/amneziawg-dkms
tar -czf package/usr/share/amneziawg-dkms/amneziawg-1.0.0.dkms.tar.gz \
 -C "$archive_dir" dkms_main_tree dkms_source_tree
`

func RunModuleStages(ctx context.Context, run provisioning.RunCommand, prefix ...string) error {
	for _, component := range []uninstall.Component{uninstall.AmneziaModule, uninstall.AmneziaTools} {
		if _, err := run(ctx, uninstall.PrepareScript(component)); err != nil {
			return err
		}
	}

	work, err := provisioning.StageWorkDirectory(ctx, "amnezia")
	if err != nil {
		return err
	}
	for _, stage := range ModuleStages(work) {
		if len(prefix) > 0 {
			stage.ID = prefix[0] + stage.ID
		}
		if err := provisioning.RunStage(ctx, run, stage); err != nil {
			return err
		}
	}
	return nil
}

func (c *Client) ProvisionStages(ctx context.Context, input InterfaceOptions) error {
	run := func(ctx context.Context, script string) (string, error) {
		return c.runSSH(ctx, script)
	}
	// Do not start a new executor over a legacy process, including activating.
	running, err := c.InstallerRunning(ctx)
	if err != nil {
		return err
	}
	if running {
		return provisioning.WaitForStage(ctx, "Waiting for the previous Amnezia installer")
	}
	if err = RunModuleStages(ctx, run); err != nil {
		return err
	}
	if input.Configuration == nil {
		return fmt.Errorf("persisted initial Amnezia configuration is required")
	}
	raw, err := InitialConfiguration(*input.Configuration)
	if err != nil {
		return err
	}
	script := preserveRouterAdvertisements + `
printf 'net.ipv4.ip_forward = 1\n' >/etc/sysctl.d/98-lazgate-awg-forwarding.conf
sysctl -p /etc/sysctl.d/98-lazgate-awg-forwarding.conf
install -d -m 700 /etc/amnezia/amneziawg
modprobe amneziawg
modprobe ip_set_hash_net
modprobe xt_set
` + provisioning.InitialFile("/etc/amnezia/amneziawg/awg0.conf", raw, "600", "root", "root") + `
install -d -m 700 /var/lib/lazgate-amnezia-agent/provision
printf 'native-2\n' >/var/lib/lazgate-amnezia-agent/provision/native-installer
printf '0\n' >/var/lib/lazgate-amnezia-agent/provision/exit-code
`
	_, err = run(ctx, script)
	return err
}

// RecoverLegacyPoll never equates missing exit-code with a running process.
const legacyProcessProbe = `if systemctl is-active --quiet lazgate-amnezia-agent-install.service || test "$(systemctl show -p ActiveState --value lazgate-amnezia-agent-install.service)" = activating; then echo running; else echo unknown; fi`

// Read the current inventory for every verification, not only the targets saved
// by the previous build. This probe does not mutate the build's input snapshot.
const currentModuleKernels = `test -d "/lib/modules/$(uname -r)/build/include"
current_kernels=$(for headers in /lib/modules/*/build/include; do
 test -d "$headers" || continue
 kernel=${headers%/build/include}; kernel=${kernel##*/}
 printf '%s\n' "$kernel"
done | sort -u)
`

const verifyModuleKernels = currentModuleKernels + `test -s built-kernels
test "$current_kernels" = "$(cat built-kernels)" || { echo 'Kernel inventory changed: rebuild required'; exit 1; }
`

// The destination is inside the operation's private source tree. Only the
// staging sibling may be discarded after interruption; published or foreign
// content must match the verified source before it can be reused.
func publishModuleSources(work string) string {
	target := work + "/source/amneziawg-1.0.0"
	return "target=" + util.ShellQuote(target) + `
test ! -L "$target"
if test -e "$target"; then
 diff -qr "$src" "$target"
 (cd "$target"; sha256sum -c "` + work + `/sources.sha256.next")
else
 rm -rf "$target.next"
 cp -a "$src" "$target.next"
 diff -qr "$src" "$target.next"
 sync
 mv "$target.next" "$target"
fi
`
}
