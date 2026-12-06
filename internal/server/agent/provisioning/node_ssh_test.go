package provisioning

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNodeLargeScriptViaStdin(t *testing.T) {
	// A disposable sudo stand-in verifies the production wrapper supplies only
	// small arguments, then starts the actual nested shell. No host changes.
	directory := t.TempDir()
	sudo := `#!/bin/sh
[ "$#" -eq 3 ] && [ "$1" = -n ] && [ "$2" = sh ] && [ "$3" = -s ] || exit 91
shift
exec "$@"
`
	if err := os.WriteFile(filepath.Join(directory, "sudo"), []byte(sudo), 0700); err != nil {
		t.Fatal(err)
	}
	script := strings.Repeat("# fixture padding\n", 32768) + "cat <<'TEXT'\nLAZGATE_NODE_SCRIPT\nLAZGATE_NODE_SCRIPT_\nTEXT\nprintf '%s' 'remote shell reached'\n"
	command := exec.Command("/bin/sh", "-s")
	command.Env = append(os.Environ(), "PATH="+directory+string(os.PathListSeparator)+os.Getenv("PATH"))
	command.Stdin = strings.NewReader(nodeScriptInput(script))
	out, err := command.CombinedOutput()
	if err != nil || string(out) != "LAZGATE_NODE_SCRIPT\nLAZGATE_NODE_SCRIPT_\nremote shell reached" {
		t.Fatalf("remote launch failed: %v %s", err, out)
	}
	t.Logf("executed nested remote shell input: %d bytes", len(script))
}
