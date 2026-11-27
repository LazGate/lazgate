package native

import (
	"os"
	"path/filepath"
	"testing"
)

func TestStateFileReplacementAndFailedRename(t *testing.T) {
	for _, kind := range []stateFileKind{snapshotFile, firewallFile} {
		t.Run(map[stateFileKind]string{snapshotFile: "snapshot", firewallFile: "firewall"}[kind], func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "state")
			if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
				t.Fatal(err)
			}
			if err := writeStateFile(path, []byte("new"), kind); err != nil {
				t.Fatal(err)
			}
			raw, err := os.ReadFile(path)
			if err != nil || string(raw) != "new" {
				t.Fatalf("replacement: %q %v", raw, err)
			}
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != 0600 {
				t.Fatal("state permissions changed", err)
			}
			blocked := filepath.Join(dir, "directory")
			if err := os.Mkdir(blocked, 0700); err != nil {
				t.Fatal(err)
			}
			if err := writeStateFile(blocked, []byte("failed"), kind); err == nil {
				t.Fatal("failed rename reported success")
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 2 {
				t.Fatalf("temporary file leaked: %v %v", entries, err)
			}
			raw, err = os.ReadFile(path)
			if err != nil || string(raw) != "new" {
				t.Fatal("unrelated committed state changed")
			}
		})
	}
}
