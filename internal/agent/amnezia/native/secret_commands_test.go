package native

import (
	"bytes"
	"context"
	container "laz/internal/agent/common/command"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestPSKTmpfsMountCheckUsesLastVisibleCoveringMount(t *testing.T) {
	const awkProgram = `$5 == "/" || $5 == "/dev" || $5 == "/dev/shm" { split($0, fields, " - "); split(fields[2], fs); visible_fstype = fs[1] } END { exit visible_fstype != "tmpfs" }`
	cases := []struct {
		name      string
		mountinfo string
		wantPass  bool
	}{
		{"only tmpfs", "35 24 0:29 / /dev/shm rw,nosuid,nodev - tmpfs shm rw\n", true},
		{"only persistent filesystem", "35 24 8:1 /var/shm /dev/shm rw - ext4 /dev/sda1 rw\n", false},
		{"tmpfs shadowed by persistent overmount", "35 24 0:29 / /dev/shm rw,nosuid,nodev - tmpfs shm rw\n36 24 8:1 /var/shm /dev/shm rw - ext4 /dev/sda1 rw\n", false},
		{"persistent filesystem shadowed by tmpfs exact overmount", "35 24 8:1 /var/shm /dev/shm rw - ext4 /dev/sda1 rw\n36 24 0:29 / /dev/shm rw,nosuid,nodev - tmpfs shm rw\n", true},
		{"tmpfs exact mount shadowed by persistent dev overmount", "35 24 0:29 / /dev/shm rw - tmpfs shm rw\n36 24 8:1 / /dev rw - ext4 /dev/sda1 rw\n", false},
		{"persistent dev overmount shadowed by tmpfs exact mount", "35 24 8:1 / /dev rw - ext4 /dev/sda1 rw\n36 24 0:29 / /dev/shm rw - tmpfs shm rw\n", true},
		{"persistent root mount", "35 24 8:1 / / rw - ext4 /dev/sda1 rw\n", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := exec.Command("awk", awkProgram)
			cmd.Stdin = strings.NewReader(tc.mountinfo)
			err := cmd.Run()
			if gotPass := err == nil; gotPass != tc.wantPass {
				t.Fatalf("pass = %t, want %t; err = %v", gotPass, tc.wantPass, err)
			}
		})
	}
}

func TestPSKStdinScriptCleansTmpfsDirectoryOnTERM(t *testing.T) {
	if err := exec.Command("sh", "-c", "[ -d /dev/shm ] && [ -w /dev/shm ]").Run(); err != nil {
		t.Skipf("requires writable Linux /dev/shm: %v", err)
	}
	binDir := t.TempDir()
	pskDir, err := newPSKTmpfsDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(pskDir) })
	readyPath := filepath.Join(t.TempDir(), "awg-ready")
	for name, body := range map[string]string{
		"awk": "#!/bin/sh\nexit 0\n",

		"awg": "#!/bin/sh\n: > \"$TEST_AWG_READY\"\nwhile :; do sleep 1; done\n",
	} {
		path := filepath.Join(binDir, name)
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("sh", "-ceu", pskStdinScript, "sh", "awg", "false", "awg0", "peer", pskDir)
	cmd.Stdin = strings.NewReader("shell-test-psk\n")
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	cmd.Env = append(os.Environ(), "PATH="+binDir+":"+os.Getenv("PATH"), "TEST_PSK_DIR="+pskDir, "TEST_AWG_READY="+readyPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(pskDir, "psk")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			t.Fatalf("PSK file was not created; output: %s", output.String())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected non-zero exit after TERM")
	}
	if _, err := os.Stat(pskDir); !os.IsNotExist(err) {
		t.Fatalf("PSK directory remains after TERM: %v", err)
	}
}

func TestSecretCommandsUseConfiguredAWGWithoutSudoShell(t *testing.T) {
	runner := &fakeRunner{}
	facade := New(Options{Runtime: container.New(container.WithRunner(runner)), AWGBinaryPath: "/usr/local/bin/awg", UseSudo: true})
	if err := applyPeer(facade, context.Background(), "peer", PeerOptions{PresharedKey: "secret-psk"}); err != nil {
		t.Fatal(err)
	}
	if err := applyInterface(facade, context.Background(), InterfaceConfig{
		PrivateKey: "private", HeaderProtectionKey: "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAE=",
		ListenPort: 51820, S1: 12, S2: 12, S3: 12, S4: 12,
	}); err != nil {
		t.Fatal(err)
	}
	for _, argv := range runner.argvs {
		if reflect.DeepEqual(argv, []string{"sudo", "-n", "ip", "address", "replace", "10.8.1.1/24", "dev", "awg0"}) {
			continue
		}
		if !reflect.DeepEqual(argv[:2], []string{"sh", "-ceu"}) || !reflect.DeepEqual(argv[4:6], []string{"/usr/local/bin/awg", "true"}) {
			t.Fatalf("argv=%q", argv)
		}
		if !strings.Contains(argv[2], `sudo -n "$awg_binary" "$@"`) {
			t.Fatal("missing restricted awg elevation")
		}
	}
	args := runner.argvs[1]
	for i, arg := range args {
		if (arg == "i1" || arg == "i5") && (i+1 >= len(args) || args[i+1] != "") {
			t.Fatal("empty I parameters must explicitly clear runtime CPS")
		}
	}
}
