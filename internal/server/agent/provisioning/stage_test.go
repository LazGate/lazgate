package provisioning

import (
	"context"
	"errors"
	"fmt"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStageReconciliation(t *testing.T) {
	for _, tc := range []struct {
		state           string
		attempt         int
		starts          int
		pending, failed bool
	}{
		{"absent", 0, 1, true, false}, {"running", 1, 0, true, false}, {"done", 1, 0, false, false}, {"stopped", 1, 1, true, false}, {"failed", 2, 1, true, false}, {"failed", 3, 0, false, true}, {"intervention", 1, 0, false, true}, {"cancelled", 1, 0, false, true}, {"plan_mismatch", 1, 0, false, true},
	} {
		t.Run(tc.state+string(rune('0'+tc.attempt)), func(t *testing.T) {
			ctx := WithStages(context.Background(), util.New(), util.UUID{})
			starts := 0
			run := func(_ context.Context, s string) (string, error) {
				if strings.Contains(s, "LAZGATE_STAGE_V1") {
					return "LAZGATE_STAGE_V1\n" + tc.state + "\n" + string(rune('0'+tc.attempt)) + "\nboot\nkernel\naction\nunknown\nreason", nil
				}
				starts++
				return "", nil
			}
			err := RunStage(ctx, run, Stage{ID: "build", Version: 1, Actions: []StageAction{{ID: "compile", Run: "true", Verify: "true"}}})
			if starts != tc.starts || errors.Is(err, ErrStagePending) != tc.pending || (err != nil && !errors.Is(err, ErrStagePending)) != tc.failed {
				t.Fatalf("starts=%d err=%v", starts, err)
			}
		})
	}
}
func TestStageLostAcknowledgement(t *testing.T) {
	ctx := WithStages(context.Background(), util.New(), util.UUID{})
	plan := Stage{ID: "install", Version: 1, Actions: []StageAction{{ID: "binary", Run: "true", Verify: "true"}}}
	starts := 0
	active := false
	run := func(_ context.Context, s string) (string, error) {
		if strings.Contains(s, "LAZGATE_STAGE_V1") {
			state := "absent"
			if active {
				state = "running"
			}
			return "LAZGATE_STAGE_V1\n" + state + "\n1\nboot\nkernel\nbinary\nunknown", nil
		}
		starts++
		active = true
		return "", errors.New("SSH disconnected after start")
	}
	for i := 0; i < 2; i++ {
		if err := RunStage(ctx, run, plan); !errors.Is(err, ErrStagePending) {
			t.Fatal(err)
		}
	}
	if starts != 1 {
		t.Fatalf("duplicate start: %d", starts)
	}
}
func TestStageJobCrashRecovery(t *testing.T) {
	for _, scenario := range []string{"complete", "crash after effect", "failure limit", "cancel"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			bin := filepath.Join(dir, "bin")
			if err := os.Mkdir(bin, 0700); err != nil {
				t.Fatal(err)
			}
			write := func(name, body string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0700); err != nil {
					t.Fatal(err)
				}
			}
			write("bin/flock", "#!/bin/sh\nexit 0\n")
			write("bin/sync", "#!/bin/sh\nexit 0\n")
			write("bin/sha256sum", "#!/bin/sh\nshasum -a 256 \"$@\"\n")
			write("plan", "fixture")
			write("inputs.sh", "true\n")
			// Use epoch through the same shell as the production runner.
			cmd := exec.Command("date", "+%s")
			epoch, err := cmd.Output()
			if err != nil {
				t.Fatal(err)
			}
			write("created", string(epoch))
			action := "echo effect >>effects\ntouch applied\n"
			if scenario == "crash after effect" {
				action += "kill -KILL \"$PPID\"\n"
			}
			if scenario == "failure limit" {
				action = "echo failure\nexit 42\n"
			}
			write("apply.run", action)
			write("apply.verify", "test -f applied\n")
			write("apply.recover", "echo recovered >>recoveries\n")
			p := Stage{ID: "build", Version: 1, Actions: []StageAction{{ID: "apply", Run: action, Verify: "test -f applied"}}}
			body := strings.ReplaceAll(stageJob(dir, p), uninstall.HostLockScript, "exec 7>"+util.ShellQuote(filepath.Join(dir, "execution.lock"))+"\nflock 7\n")
			write("job", body)
			run := func() error {
				cmd := exec.Command("sh", filepath.Join(dir, "job"))
				cmd.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin")
				return cmd.Run()
			}
			if scenario == "cancel" {
				write("cancel-request", "")
			}
			first := run()
			if scenario == "complete" && first != nil {
				t.Fatal(first)
			}
			if scenario == "crash after effect" && first == nil {
				t.Fatal("expected process kill")
			}
			_ = run()
			if scenario == "failure limit" {
				_ = run()
				_ = run()
				raw, _ := os.ReadFile(filepath.Join(dir, "attempt"))
				if strings.TrimSpace(string(raw)) != "3" {
					t.Fatal(string(raw))
				}
				raw, _ = os.ReadFile(filepath.Join(dir, "state"))
				if strings.TrimSpace(string(raw)) != "intervention" {
					t.Fatal(string(raw))
				}
				return
			}
			raw, _ := os.ReadFile(filepath.Join(dir, "effects"))
			if scenario == "cancel" {
				if len(raw) > 0 {
					t.Fatal("cancelled action ran")
				}
				return
			}
			if string(raw) != "effect\n" {
				t.Fatalf("effect repeated %q", raw)
			}
			if _, err := os.Stat(filepath.Join(dir, "attempt-1.log")); err != nil {
				t.Fatal("lost previous attempt log", err)
			}
			raw, _ = os.ReadFile(filepath.Join(dir, "state"))
			if strings.TrimSpace(string(raw)) != "done" {
				t.Fatalf("not recovered: %s", raw)
			}
		})
	}
}
func TestStageGeneratedShell(t *testing.T) {
	id := util.New()
	p := SystemUpgradeStage()
	for _, script := range []string{stageStartScript(id, util.UUID{}, p), stageObservePlanScript(id, p), stageCancelScript(id), stageJob("/tmp/stage", p), p.Actions[0].Run, DependencyStage(BaseDependencies).Actions[0].Run} {
		c := exec.Command("sh", "-n")
		c.Stdin = strings.NewReader(script)
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("%v %s\n%s", err, out, script)
		}
	}
}

func TestStageObservationSynchronizesActionsWithoutStartingWork(t *testing.T) {
	dir := t.TempDir()
	id := util.New()
	remote := stageDirectory(id, "install")
	plan := Stage{ID: "install", Version: 1, Actions: []StageAction{{ID: "first", Run: "echo effect >>effects; touch applied", Verify: "test -f applied"}, {ID: "second", Run: "touch checked", Verify: "test -f checked"}}}
	write := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0700); err != nil {
			t.Fatal(err)
		}
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"flock", "sync"} {
		write("bin/"+name, "#!/bin/sh\nexit 0\n")
	}
	write("bin/sha256sum", "#!/bin/sh\nshasum -a 256 \"$@\"\n")
	write("bin/stat", "#!/bin/sh\nwc -c <\"$3\"\n")
	write("bin/systemctl", `#!/bin/sh
printf '%s\n' "$*" >>"$FIXTURE/probes"
case "$*" in *ActiveState*) echo inactive;; *ExecMainCode*) echo 1;; *ExecMainStatus*) echo 0;; esac
`)
	write("boot", id.String())
	write("plan", stageFingerprint(remote, plan))
	write("inputs.sh", "true\n")
	epoch, err := exec.Command("date", "+%s").Output()
	if err != nil {
		t.Fatal(err)
	}
	write("created", string(epoch))
	for _, a := range plan.Actions {
		write(a.ID+".run", a.Run)
		write(a.ID+".verify", a.Verify)
		write(a.ID+".recover", "true")
	}
	replace := strings.NewReplacer(uninstall.HostLockScript, "exec 7>"+util.ShellQuote(dir+"/lock")+"\nflock 7\n", remote, dir, "/proc/sys/kernel/random/boot_id", dir+"/boot")
	run := func(body string) string {
		t.Helper()
		c := exec.Command("sh", "-ec", replace.Replace(body))
		c.Dir = dir
		c.Env = append(os.Environ(), "PATH="+bin+":/usr/bin:/bin", "FIXTURE="+dir)
		out, e := c.CombinedOutput()
		if e != nil {
			log, _ := os.ReadFile(filepath.Join(dir, "attempt-1.log"))
			t.Fatalf("%v: %s %s", e, out, log)
		}
		return string(out)
	}
	run(stageJob(remote, plan))
	for n := 0; n < 2; n++ {
		out := run(stageObservePlanScript(id, plan))
		s, e := parseStageObservation(out)
		if e != nil || s.State != "done" || len(s.Actions) != 2 || s.StartedAtMS == 0 || s.FinishedAtMS == 0 {
			t.Fatalf("%+v %v %s", s, e, out)
		}
		for _, a := range s.Actions {
			if a.State != "done" || a.ExitCode == nil || *a.ExitCode != 0 {
				t.Fatalf("%+v", a)
			}
		}
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "probes"))
	if strings.Contains(string(calls), "start") {
		t.Fatal("observation started a service")
	}
	effects, _ := os.ReadFile(filepath.Join(dir, "effects"))
	if string(effects) != "effect\n" {
		t.Fatal("observation repeated a mutation")
	}
}

func TestSystemStagePlannedAndUnexpectedReboot(t *testing.T) {
	for _, scenario := range []string{"planned", "unexpected"} {
		t.Run(scenario, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.MkdirAll(filepath.Join(dir, "bin"), 0700); err != nil {
				t.Fatal(err)
			}
			write := func(name, value string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0700); err != nil {
					t.Fatal(err)
				}
			}
			write("boot", "original\n")
			write("kernel", "6.8\n")
			write("target", "6.9\n")
			if scenario == "planned" {
				write("reboot-required", "")
			} else {
				write("crash", "")
				write("target", "6.8\n")
			}
			commands := map[string]string{
				"uname": `cat "$FIXTURE/kernel"`,
				"find":  `printf 'vmlinuz-'; cat "$FIXTURE/target"`,
				"sort":  "cat", "sync": "exit 0", "apt-mark": "exit 0",
				"systemctl":  `echo "$*" >>"$FIXTURE/reboots"`,
				"dpkg-query": `echo ordinary-package unpacked`,
				"dpkg":       `if test "$1" = --audit; then test ! -f "$FIXTURE/dirty" || echo interrupted; elif test "$1" = --configure; then rm -f "$FIXTURE/dirty"; echo recovery >>"$FIXTURE/recovered"; fi`,
				"apt-get": `case "$*" in *'upgrade -y'*)
 echo upgrade >>"$FIXTURE/upgrades"
 if test -f "$FIXTURE/crash"; then rm "$FIXTURE/crash";touch "$FIXTURE/dirty";kill -KILL "$PPID";fi
 ;; esac`,
			}
			for name, body := range commands {
				write("bin/"+name, "#!/bin/sh\n"+body+"\n")
			}
			p := SystemUpgradeStage()
			replace := strings.NewReplacer("/proc/sys/kernel/random/boot_id", dir+"/boot", "/proc/[0-9]*/comm", dir+"/proc-none/*/comm", "/var/run/reboot-required", dir+"/reboot-required")
			run := func(body string) error {
				c := exec.Command("sh", "-ec", replace.Replace(body))
				c.Dir = dir
				c.Env = append(os.Environ(), "PATH="+dir+"/bin:/usr/bin:/bin", "FIXTURE="+dir)
				return c.Run()
			}
			if err := run(p.Actions[0].Run); err == nil {
				t.Fatal("first attempt must be interrupted or request a reboot")
			}
			if err := run(p.Actions[0].Verify); err == nil {
				t.Fatal("reboot alone is not success")
			}
			write("boot", "after-reboot\n")
			if scenario == "planned" {
				write("kernel", "6.9\n")
				_ = os.Remove(filepath.Join(dir, "reboot-required"))
			}
			if err := run(p.Actions[0].Run); err != nil {
				t.Fatal("did not resume", err)
			}
			if err := run(p.Actions[0].Verify); err != nil {
				t.Fatal("not confirmed", err)
			}
			if scenario == "unexpected" {
				if _, err := os.Stat(filepath.Join(dir, "recovered")); err != nil {
					t.Fatal("dpkg was not recovered")
				}
			}
			before, _ := os.ReadFile(filepath.Join(dir, "upgrades"))
			if err := run(p.Actions[0].Verify); err != nil {
				t.Fatal(err)
			}
			after, _ := os.ReadFile(filepath.Join(dir, "upgrades"))
			if string(before) != string(after) {
				t.Fatal("verification ran upgrade")
			}
		})
	}
}

func TestCancellationRequiresObservedStopAndFencesDelayedLaunch(t *testing.T) {
	for _, tc := range []struct {
		name, status string
		code         int
		want         string
		fail         bool
	}{
		{"active", "LoadState=loaded\nActiveState=active\nJob=0\n", 0, "RUNNING", false},
		{"queued", "LoadState=loaded\nActiveState=inactive\nJob=42 /job/42\n", 0, "RUNNING", false},
		{"unknown", "", 1, "", true},
		{"stopped", "LoadState=loaded\nActiveState=inactive\nJob=0\n", 0, "STOPPED", false},
		{"absent", "LoadState=not-found\n", 1, "STOPPED", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			bin := filepath.Join(dir, "bin")
			os.Mkdir(bin, 0700)
			// The host test checks the generated shell's state handling; Linux fixtures
			// separately exercise the real flock implementation.
			os.WriteFile(filepath.Join(bin, "flock"), []byte("#!/bin/sh\nexit 0\n"), 0700)
			os.WriteFile(filepath.Join(bin, "systemctl"), []byte("#!/bin/sh\nprintf '%s' \"$UNIT_STATE\"\nexit \"$UNIT_CODE\"\n"), 0700)
			id, retry := util.New(), util.New()
			run := func(script string) (string, error) {
				script = strings.ReplaceAll(script, stageRoot, filepath.Join(dir, "stages"))
				script = strings.ReplaceAll(script, "/etc/systemd/system/", dir+"/units/")
				cmd := exec.Command("sh", "-s")
				cmd.Stdin = strings.NewReader(script)
				cmd.Env = append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"), "UNIT_STATE="+tc.status, "UNIT_CODE="+fmt.Sprint(tc.code))
				output, err := cmd.CombinedOutput()
				return string(output), err
			}
			out, err := run(stageCancelScript(id, retry.String()))
			if (err != nil) != tc.fail || !tc.fail && strings.TrimSpace(out) != tc.want {
				t.Fatal(out, err)
			}
			if tc.fail {
				return
			}
			out, err = run(stageStartScript(id, retry, Stage{ID: "fixture", Version: 1, Actions: []StageAction{{ID: "noop", Run: "true", Verify: "true"}}}))
			if err == nil || !strings.Contains(out, "cancellation already requested") {
				t.Fatal("delayed launch escaped cancellation", out, err)
			}
		})
	}
}

func TestStageJournalSeparatesTargetsAndKeepsRedeliveryIdentity(t *testing.T) {
	recorder := &memoryActionRecorder{}
	ctx := WithActionRecorder(WithStages(context.Background(), util.New(), util.New()), recorder, util.New(), "reinstall.cascade")
	plan := Stage{ID: "install", Actions: []StageAction{{ID: "module", Run: "true", Verify: "true"}}}
	observation := StageObservation{State: "done", Attempt: 1, Actions: []StageActionObservation{{ID: "module", State: "done"}}}
	first, second := util.New(), util.New()
	for _, target := range []util.UUID{first, second, first} {
		SetStageTarget(ctx, target)
		if err := recordStage(ctx, plan, observation); err != nil {
			t.Fatal(err)
		}
	}
	if len(recorder.actions) != 6 {
		t.Fatal("missing actions")
	}
	if recorder.actions[0].ID == recorder.actions[2].ID || recorder.actions[1].ID == recorder.actions[3].ID {
		t.Fatal("targets overwrite each other")
	}
	if recorder.actions[0].ID != recorder.actions[4].ID || recorder.actions[1].ID != recorder.actions[5].ID {
		t.Fatal("redelivery identity changed")
	}
}
