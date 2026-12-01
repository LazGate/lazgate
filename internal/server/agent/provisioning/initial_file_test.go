package provisioning

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInitialFileRejectsAllSymlinkParents(t *testing.T) {
	for _, suffix := range []string{"key", "child/key"} {
		t.Run(suffix, func(t *testing.T) {
			root, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			real := filepath.Join(root, "real")
			if err = os.MkdirAll(filepath.Join(real, "child"), 0700); err != nil {
				t.Fatal(err)
			}
			linked := filepath.Join(root, "linked")
			if err = os.Symlink(real, linked); err != nil {
				t.Fatal(err)
			}
			script := InitialFile(filepath.Join(linked, suffix), "sensitive", "600", "root", "root")
			cmd := exec.Command("sh", "-c", script)
			out, err := cmd.CombinedOutput()
			if err == nil || !strings.Contains(string(out), "parent is a symlink") {
				t.Fatalf("generated shell failed to reject parent: %v %s", err, out)
			}
			if _, err = os.Stat(filepath.Join(real, suffix)); !os.IsNotExist(err) {
				t.Fatal("wrote through symlink")
			}
		})
	}
}
