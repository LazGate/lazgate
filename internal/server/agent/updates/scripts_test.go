package updates

import (
	"context"
	"laz/internal/server/agent/provisioning/uninstall"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"laz/internal/common/util"
)

func TestLaunchLargeScriptViaStdin(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Fatal("python3 is required for launch regression test")
	}
	plan := Plan{ID: util.New(), Inventory: Inventory{Blocked: strings.Repeat("x", 256<<10)}}
	script, err := LaunchScript(plan, OfficialBase+"/download/v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	// Exercise the real generated payload and Python parser, substituting only
	// host mutations. This must also run on Linux, where one argv is often 128 KiB.
	marker := "with life.locked():\n    launch("
	probe := `def launch(plan, base, executor, lifecycle):
    assert len(plan['inventory']['blocked']) == 262144
    assert 'def execute(' in executor
    assert 'def cleanup(' in lifecycle
    assert base.endswith('/download/v1.0.0')
    print('launch reached')
life.locked = contextlib.nullcontext
`
	if strings.Count(script, marker) != 1 {
		t.Fatal("missing launch entrypoint")
	}
	script = strings.Replace(script, marker, probe+marker, 1)
	if len(script) < 128<<10 {
		t.Fatal("fixture no longer crosses Linux single-argument boundary")
	}
	command := exec.Command("/bin/sh", "-s")
	command.Stdin = strings.NewReader(script)
	out, err := command.CombinedOutput()
	if err != nil || string(out) != "launch reached\n" {
		t.Fatalf("launch failed (%d input bytes): %v %s", len(script), err, out)
	}
	t.Logf("executed generated launch: %d bytes over stdin", len(script))
}

func TestPythonStdinPreservesArgumentsAndHeredocContent(t *testing.T) {
	source := "import sys\nvalue = '''\nLAZGATE_UPDATE_PYTHON\nLAZGATE_UPDATE_PYTHON_\n'''\nassert 'LAZGATE_UPDATE_PYTHON' in value\nprint(sys.argv[1])"
	argument := "literal ' $(false) `false`"
	command := exec.Command("/bin/sh", "-s")
	command.Stdin = strings.NewReader(pythonScript(source, argument))
	out, err := command.CombinedOutput()
	if err != nil || string(out) != argument+"\n" {
		t.Fatalf("stdin framing changed data: %v %s", err, out)
	}
}

func TestObservationPageControlBytes(t *testing.T) {
	id := util.New()
	observe, err := ControlScript(id, "observe")
	if err != nil {
		t.Fatal(err)
	}
	ack, err := ControlScript(id, "journal-ack", 8)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("observe %d bytes, journal-ack %d bytes", len(observe), len(ack))
	if len(observe)+len(ack) > 4<<10 {
		t.Fatal("poll sends excessive repeated executor source")
	}
}

func TestMissingPageSourcesUseStandaloneObserverOnce(t *testing.T) {
	id := util.New()
	quick, _ := ControlScript(id, "observe")
	full, _ := StandaloneControlScript(id, "observe")
	scripts := []string{quick, full}
	svc := Service{RunRemote: func(_ context.Context, _ util.UUID, script string) (string, error) {
		if len(scripts) == 0 || scripts[0] != script {
			t.Fatal("unexpected observation script")
		}
		scripts = scripts[1:]
		if len(scripts) == 1 {
			return missingControlSource + "\n", nil
		}
		return `{"state":"not_started"}`, nil
	}}
	out, err := svc.ReadJournalPage(t.Context(), util.New(), id, "observe")
	if err != nil || len(scripts) != 0 || out != `{"state":"not_started"}` {
		t.Fatal(out, err)
	}
}

func TestPageLoaderExecutesOnlyMatchingSourceFiles(t *testing.T) {
	dir := t.TempDir()
	for name, source := range map[string]string{"executor.py": executorSource, "lifecycle.py": uninstall.PythonSource()} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0600); err != nil {
			t.Fatal(err)
		}
	}
	source := strings.Replace(pageSource(), "pathlib.Path('/var/lib/lazgate/updates', sys.argv[2])", "pathlib.Path(sys.argv[2])", 1)
	// Import the real executor without running a privileged operation on this machine.
	source = strings.Replace(source, "exec(executor)", "env = {'__name__':'fixture'}\n    exec(executor,env)\n    assert callable(env['journal_ack'])\n    print('loaded')", 1)
	for _, want := range []string{"loaded", missingControlSource} {
		cmd := exec.Command("python3", "-", "observe", dir)
		cmd.Stdin = strings.NewReader(source)
		out, err := cmd.CombinedOutput()
		if err != nil || strings.TrimSpace(string(out)) != want {
			t.Fatal(string(out), err)
		}
		if err = os.WriteFile(filepath.Join(dir, "executor.py"), []byte("raise RuntimeError('wrong source')"), 0600); err != nil {
			t.Fatal(err)
		}
	}
}
