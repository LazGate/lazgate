package provisioning

import (
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestUpgradeJobLifecycle(t *testing.T) {
	for _, scenario := range []string{"complete", "apt failure", "reboot resume", "wrong kernel", "cycle limit", "reboot request failure"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "bin")
			if err := os.Mkdir(bin, 0700); err != nil {
				t.Fatal(err)
			}
			write := func(name, value string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
					t.Fatal(err)
				}
			}
			write("boot", "original-boot")
			write("kernel", "6.8.0")
			write("target", "6.8.0")
			commands := map[string]string{
				"flock": "exit 0", "sync": "exit 0", "sort": "cat",
				"uname": "cat \"$FIXTURE/kernel\"",
				"find":  "printf 'vmlinuz-'; cat \"$FIXTURE/target\"; printf '\\n'",
				"dpkg":  "exit 0", "apt-mark": "echo held-package",
				"systemctl": "printf '%s\\n' \"$*\" >>\"$FIXTURE/systemctl-calls\"\nif test \"$1\" = reboot && test -f \"$FIXTURE/fail-reboot\"; then exit 1; fi",
				"apt-get": `printf '%s\n' "$*" >>"$FIXTURE/apt-calls"
if test -f "$FIXTURE/fail-apt"; then echo 'repository unavailable' >&2; exit 100; fi
exit 0`,
			}
			for name, body := range commands {
				if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+body+"\n"), 0700); err != nil {
					t.Fatal(err)
				}
			}
			body := strings.ReplaceAll(upgradeJob("test-upgrade", util.ShellQuote(dir)), uninstall.HostLockScript, "exec 7>"+util.ShellQuote(filepath.Join(dir, "execution.lock"))+"\nflock 7\n")
			body = strings.NewReplacer("/proc/sys/kernel/random/boot_id", filepath.Join(dir, "boot"), "/var/run/reboot-required", filepath.Join(dir, "reboot-required")).Replace(body)
			write("job", body)
			run := func() error {
				cmd := exec.Command("/bin/sh", filepath.Join(dir, "job"))
				cmd.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin", "FIXTURE="+dir)
				return cmd.Run()
			}
			if scenario == "apt failure" {
				write("fail-apt", "")
			}
			if scenario == "reboot resume" || scenario == "wrong kernel" || scenario == "cycle limit" {
				write("reboot-required", "")
				write("target", "6.9.0")
			}
			if scenario == "reboot request failure" {
				write("fail-reboot", "")
				write("reboot-required", "")
			}
			if scenario == "cycle limit" {
				write("round", "2")
			}
			err := run()
			if scenario == "apt failure" || scenario == "cycle limit" || scenario == "reboot request failure" {
				if err == nil {
					t.Fatal("failure ignored")
				}
				if _, e := os.Stat(filepath.Join(dir, "done")); e == nil {
					t.Fatal("false completion")
				}
				return
			}
			if err != nil {
				log, _ := os.ReadFile(filepath.Join(dir, "output.log"))
				t.Fatalf("job: %v %s", err, log)
			}
			if scenario == "reboot resume" || scenario == "wrong kernel" {
				if _, e := os.Stat(filepath.Join(dir, "done")); e == nil {
					t.Fatal("completed before reboot")
				}
				boot, _ := os.ReadFile(filepath.Join(dir, "reboot-boot"))
				if strings.TrimSpace(string(boot)) != "original-boot" {
					t.Fatal("lost reboot checkpoint")
				}
				calls, _ := os.ReadFile(filepath.Join(dir, "systemctl-calls"))
				if !strings.Contains(string(calls), "reboot --no-block") {
					t.Fatal("missing reboot")
				}
				write("boot", "new-boot")
				os.Remove(filepath.Join(dir, "reboot-required"))
				if scenario == "reboot resume" {
					write("kernel", "6.9.0")
				}
				err = run()
				if scenario == "wrong kernel" {
					if err == nil {
						t.Fatal("wrong kernel accepted")
					}
					return
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if _, e := os.Stat(filepath.Join(dir, "done")); e != nil {
				t.Fatal("not completed", e)
			}
			before, _ := os.ReadFile(filepath.Join(dir, "apt-calls"))
			if err := run(); err != nil {
				t.Fatal(err)
			}
			after, _ := os.ReadFile(filepath.Join(dir, "apt-calls"))
			if string(before) != string(after) {
				t.Fatal("completed job ran twice")
			}
		})
	}
}
func TestUpgradeLauncherSyntax(t *testing.T) {
	cmd := exec.Command("sh", "-n")
	cmd.Stdin = strings.NewReader(UpgradeScript(util.New()))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
}
