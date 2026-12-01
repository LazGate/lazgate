package native

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	agentprovisioning "laz/internal/server/agent/provisioning"
)

func TestAWGPackageProfiles(t *testing.T) {
	seen := map[string]bool{}
	for _, platform := range awgPlatforms {
		if seen[platform.Release] {
			t.Fatal("duplicate platform")
		}
		seen[platform.Release] = true
		for _, pkg := range []awgPackage{platform.Tools, platform.DKMS} {
			if pkg.SHA256.IsZero() {
				t.Fatal("invalid SHA256")
			}
			if !strings.Contains(awgSelectPlatformScript(), agentprovisioning.ShellQuote(pkg.SHA256.String())) {
				t.Fatal("package checksum missing from shell script")
			}
			if !strings.HasPrefix(pkg.URL, "https://ppa.launchpadcontent.net/amnezia/ppa/ubuntu/pool/") || !strings.Contains(pkg.URL, pkg.Version) || !strings.Contains(pkg.Version, "ubuntu"+platform.Release+".1") {
				t.Fatal("mixed-release package profile")
			}
		}
	}
	if len(seen) != 2 || !seen["24.04"] || !seen["26.04"] {
		t.Fatal("supported Ubuntu releases changed")
	}
	launch := awgLaunchScript(InterfaceOptions{Subnet: "10.8.1.0/24"})
	if strings.Contains(launch, "./dkms.deb ./tools.deb") || !strings.Contains(launch, "dpkg --configure amneziawg-dkms") {
		t.Fatal("DKMS must configure only after the compatibility correction")
	}
}

// Opt-in because these tests download official images/packages and run apt.
// No privilege, host mount, kernel module load or existing Compose change.
func TestAWGPackagesInUbuntuContainers(t *testing.T) {
	if os.Getenv("LAZ_TEST_AWG_PACKAGES") != "1" {
		t.Skip("set LAZ_TEST_AWG_PACKAGES=1 to verify Ubuntu package installation in Docker")
	}
	for _, platform := range awgPlatforms {
		t.Run(platform.Release, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			name := fmt.Sprintf("lazgate-awg-packages-%s-%d", strings.ReplaceAll(platform.Release, ".", ""), time.Now().UnixNano())
			defer func() {
				cleanup, stop := context.WithTimeout(context.Background(), 15*time.Second)
				defer stop()
				_ = exec.CommandContext(cleanup, "docker", "rm", "-f", name).Run()
			}()
			script := `set -eu
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install --no-install-recommends -y -qq ca-certificates curl >/dev/null
` + awgSelectPlatformScript() + `
fetch() { curl --proto '=https' --tlsv1.2 -fsSL --retry 2 --max-time 120 "$1" -o "$2"; printf '%s  %s\n' "$3" "$2" | sha256sum -c -; }
fetch "$tools_url" /tmp/tools.deb "$tools_sha256"
fetch "$dkms_url" /tmp/dkms.deb "$dkms_sha256"
test "$(dpkg-deb -f /tmp/tools.deb Version)" = "$tools_version"
test "$(dpkg-deb -f /tmp/dkms.deb Version)" = "$dkms_version"
apt-get install --no-install-recommends -y -qq /tmp/tools.deb >/dev/null
awg --version | grep -F v3.1.
test -x /usr/bin/awg-quick
test ! -e /var/lib/dkms/amneziawg
# Inspect source membership without executing DKMS or installing its files.
dpkg-deb --fsys-tarfile /tmp/dkms.deb | tar -tf - > /tmp/module-contents
grep -E '^\./usr/src/[^/]+/dkms.conf$' /tmp/module-contents
`
			if os.Getenv("LAZ_TEST_AWG_DKMS") == "1" {
				script += `
apt-get install --no-install-recommends -y -qq dkms build-essential linux-headers-generic >/dev/null
curl --proto '=https' --proto-redir '=https' -fsSL --max-time 120 https://raw.githubusercontent.com/amnezia-vpn/amneziawg-linux-kernel-module/62189503fa51bc049d826e226fdb49ee683f53f2/src/compat/compat.h -o /tmp/compat.h
printf '%s  %s\n' 8d47a358b4df0b2187788ce6f88ad63128218de1be22c78b263ef3e5d770c26b /tmp/compat.h | sha256sum -c -
dpkg --unpack /tmp/dkms.deb >/dev/null
src=/usr/src/amneziawg-1.0.0/compat/compat.h
printf '%s  %s\n' b782a60011234c9de74a7db5966a4a83234f82b0099ff568049e9a5f17a40e83 "$src" | sha256sum -c -
install -m 644 /tmp/compat.h "$src"
dpkg --configure amneziawg-dkms
for config in /usr/src/linux-headers-*-generic/.config; do
 kernel=${config%/.config}; kernel=${kernel##*/linux-headers-}
 dkms autoinstall -k "$kernel"
 test -n "$(find /lib/modules/"$kernel"/updates/dkms -name 'amneziawg.ko*' -print)"
done
dkms status
`
			}
			images := map[string]string{
				"24.04": "ubuntu:24.04@sha256:73b999393d07f2bf65a40373778a44dc9a6d54ad7718d29247d8ff9413c4d6a8",
				"26.04": "ubuntu:26.04@sha256:d66b366dac61b575bee2aef07e9c26e8070096fbe84a3d4d3eb0da069b5d76db",
			}
			image, ok := images[platform.Release]
			if !ok {
				t.Fatal("missing pinned platform image")
			}
			cmd := exec.CommandContext(ctx, "docker", "run", "--name", name, "--rm", "-i", "--platform", "linux/amd64", image, "sh", "-s")
			cmd.Stdin = strings.NewReader(script)
			out, err := cmd.CombinedOutput()
			if err != nil {
				if len(out) > 6000 {
					out = out[len(out)-6000:]
				}
				t.Fatalf("Ubuntu %s package check: %v\n%s", platform.Release, err, out)
			}
			t.Logf("Ubuntu %s amd64: tools installed/executed, tools and DKMS archives SHA256/version verified; DKMS not loaded (build test enabled=%s)", platform.Release, os.Getenv("LAZ_TEST_AWG_DKMS"))
		})
	}
}
