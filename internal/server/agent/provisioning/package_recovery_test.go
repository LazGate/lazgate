package provisioning

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInterruptedPackagesRecovery(t *testing.T) {
	for _, scenario := range []string{"healthy", "configure", "dependencies", "removal", "unknown-dkms", "corrupt", "busy", "upgrade-worker", "shutdown-waiter"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "bin")
			if err := os.MkdirAll(bin, 0700); err != nil {
				t.Fatal(err)
			}
			write := func(name, value string) {
				t.Helper()
				p := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(value), 0700); err != nil {
					t.Fatal(err)
				}
			}
			write("proc/123/comm", "idle\n")
			if scenario == "busy" {
				write("proc/123/comm", "apt\n")
			}
			if scenario == "upgrade-worker" || scenario == "shutdown-waiter" {
				write("proc/123/comm", "unattended-upgr\n")
				cmdline := "/usr/bin/python3\x00/usr/bin/unattended-upgrade\x00"
				if scenario == "shutdown-waiter" {
					cmdline = "/usr/bin/python3\x00/usr/share/unattended-upgrades/unattended-upgrade-shutdown\x00--wait-for-signal\x00"
				}
				write("proc/123/cmdline", cmdline)
			}
			write("bin/sleep", "#!/bin/sh\nexit 0\n")
			write("bin/dpkg", `#!/bin/sh
printf '%s\n' "$*" >>"$FIXTURE/dpkg-calls"
if test "$1" = --audit; then
 test "$SCENARIO" != corrupt || exit 2
 if test "$SCENARIO" != healthy && ! test -f "$FIXTURE/configured"; then echo unfinished; fi
else
 if test "$SCENARIO" = dependencies || test "$SCENARIO" = removal; then test -f "$FIXTURE/repaired" || exit 1; fi
 touch "$FIXTURE/configured"
fi
`)
			write("bin/dpkg-query", `#!/bin/sh
if test "$SCENARIO" = unknown-dkms; then echo mystery-dkms unpacked; else echo ordinary-package unpacked; fi
`)
			write("bin/apt-get", `#!/bin/sh
printf '%s\n' "$*" >>"$FIXTURE/apt-calls"
if test "$1" = -s; then
 if test "$SCENARIO" = removal; then echo 'Remv existing-package'; else echo 'Inst dependency'; fi
else touch "$FIXTURE/repaired"; fi
`)
			body := strings.ReplaceAll(PackageRecovery, "/proc/", dir+"/proc/")
			c := exec.Command("sh", "-ec", body)
			c.Dir = dir
			c.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin", "SCENARIO="+scenario, "FIXTURE="+dir)
			out, err := c.CombinedOutput()
			shouldFail := scenario == "removal" || scenario == "unknown-dkms" || scenario == "corrupt" || scenario == "busy" || scenario == "upgrade-worker"
			if (err != nil) != shouldFail {
				t.Fatalf("err=%v output=%s", err, out)
			}
			dpkg, _ := os.ReadFile(filepath.Join(dir, "dpkg-calls"))
			apt, _ := os.ReadFile(filepath.Join(dir, "apt-calls"))
			if scenario == "healthy" && strings.Contains(string(dpkg), "--configure") {
				t.Fatal("healthy database reconfigured")
			}
			if (scenario == "unknown-dkms" || scenario == "corrupt" || scenario == "busy" || scenario == "upgrade-worker") && strings.Contains(string(dpkg), "--configure") {
				t.Fatal("unsafe configure")
			}
			if scenario == "removal" && strings.Contains(string(apt), "--no-remove") {
				t.Fatal("removing plan executed")
			}
			if scenario == "dependencies" && !strings.Contains(string(apt), "--no-remove -f install -y") {
				t.Fatal("missing constrained dependency repair", string(apt))
			}
		})
	}
}
