package updates

import (
	"os/exec"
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
