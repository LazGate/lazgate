package provisioning

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func TestCleanupLauncherFramesLargeScriptAndACK(t *testing.T) {
	dir := t.TempDir()
	// Execute the real service shell locally; only systemd dispatch is substituted.
	stub := "#!/bin/sh\nwhile [ \"$1\" != /bin/sh ]; do shift; done\nexec \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "systemd-run"), []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	script := strings.Repeat("# large script payload\n", 32768) + "printf 'RESULT\\n'; read -r reply; test \"$reply\" = ACK || exit 92; printf 'CONFIRMED\\n'\n"
	launcher := strings.Replace(cleanupLauncher, "dir='/run'", "dir="+strconv.Quote(dir), 1)
	command := exec.Command("python3", "-c", launcher, strconv.Itoa(len(script)), "lazgate-cleanup-test")
	command.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	// Sending both frames together detects buffered readers swallowing the ACK.
	command.Stdin = strings.NewReader(script + "ACK\n")
	out, err := command.CombinedOutput()
	if err != nil || string(out) != "RESULT\nCONFIRMED\n" {
		t.Fatalf("%v: %s", err, out)
	}
	files, err := filepath.Glob(filepath.Join(dir, "lazgate-cleanup-test-*.sh"))
	if err != nil || len(files) != 0 {
		t.Fatalf("staging remains: %v %v", files, err)
	}
	if len(cleanupLaunchCommand("lazgate-cleanup-test", len(script))) > 8192 {
		t.Fatal("large exec argument")
	}
}

func TestCleanupLauncherRejectsIncompleteScript(t *testing.T) {
	dir := t.TempDir()
	launcher := strings.Replace(cleanupLauncher, "dir='/run'", "dir="+strconv.Quote(dir), 1)
	command := exec.Command("python3", "-c", launcher, "100", "lazgate-cleanup-test")
	command.Stdin = strings.NewReader("short")
	out, err := command.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "incomplete cleanup script") {
		t.Fatalf("%v: %s", err, out)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "lazgate-cleanup-test-*.sh"))
	if len(files) != 0 {
		t.Fatalf("incomplete staging remains: %v", files)
	}
}
