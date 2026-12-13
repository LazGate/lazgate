package native

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestModuleStagesShell(t *testing.T) {
	for _, s := range ModuleStages("/tmp/awg-stages") {
		for _, a := range s.Actions {
			for _, body := range []string{a.Run, a.Verify, a.Recover} {
				c := exec.Command("sh", "-n")
				c.Stdin = strings.NewReader(body)
				if out, err := c.CombinedOutput(); err != nil {
					t.Fatalf("%s/%s: %v %s", s.ID, a.ID, err, out)
				}
			}
		}
	}
}

// Package lifecycle only: containers do not establish reboot/power-loss or
// kernel module loading correctness. No host paths or privileged container.
func TestStagedAWGPackageLifecycle(t *testing.T) {
	if os.Getenv("LAZ_TEST_AWG_STAGES") != "1" {
		t.Skip("requires disposable Ubuntu containers")
	}
	for _, release := range []string{"24.04", "26.04"} {
		t.Run(release, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
			defer cancel()
			script := `set -eu
export DEBIAN_FRONTEND=noninteractive
apt-get update -qq
apt-get install --no-install-recommends -y ca-certificates curl dkms build-essential linux-headers-generic kmod
kernel=$(find /usr/src -maxdepth 1 -name 'linux-headers-*-generic' -printf '%f\n' | sort -V | tail -1)
kernel=${kernel#linux-headers-}
# dpkg maintainer scripts reset PATH, so simulate the booted Ubuntu kernel
# at the normal uname path inside this disposable container.
mv /usr/bin/uname /usr/bin/uname.fixture-real
printf '#!/bin/sh\nif test "$1" = -r; then echo "%s"; else /usr/bin/uname.fixture-real "$@"; fi\n' "$kernel" >/usr/bin/uname
chmod 755 /usr/bin/uname
mkdir -p /tmp/stage-fixture
cd /tmp/stage-fixture
`
			for _, s := range ModuleStages("/tmp/awg-stage-artifacts") {
				for _, a := range s.Actions {
					script += "echo 'STAGE " + s.ID + "'\n/bin/sh -se <<'LAZ_ACTION'\n" + a.Run + "\nLAZ_ACTION\n/bin/sh -se <<'LAZ_VERIFY'\n" + a.Verify + "\nLAZ_VERIFY\n"
				}
			}
			script += `test -z "$(dpkg --audit)"
test ! -e /etc/dkms/no-autoinstall
test -L /var/lib/dkms/amneziawg/1.0.0/source
test -x /etc/kernel/header_postinst.d/dkms
dpkg -r amneziawg-dkms
test -z "$(dkms status -m amneziawg -v 1.0.0)"
`
			name := fmt.Sprintf("lazgate-stages-%s-%d", release, time.Now().UnixNano())
			defer exec.Command("docker", "rm", "-f", name).Run()
			c := exec.CommandContext(ctx, "docker", "run", "--rm", "--name", name, "--platform", "linux/amd64", "-i", "ubuntu:"+release, "sh", "-s")
			c.Stdin = strings.NewReader(script)
			out, err := c.CombinedOutput()
			log := "/tmp/lazgate-stages-ubuntu-" + release + ".log"
			_ = os.WriteFile(log, out, 0600)
			if err != nil {
				if len(out) > 5000 {
					out = out[len(out)-5000:]
				}
				t.Fatalf("%v: %s (full log %s)", err, out, log)
			}
			t.Log("verified package configure/remove, prebuilt archive and preserved kernel hooks; log", log)
		})
	}
}
