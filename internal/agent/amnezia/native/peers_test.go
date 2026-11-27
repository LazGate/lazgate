package native

import (
	"context"
	"errors"
	container "laz/internal/agent/common/command"
	"reflect"
	"strings"
	"testing"
)

func TestSetPeerStreamsPSKToHostTmpfs(t *testing.T) {
	const psk = "super-secret-psk"
	runner := &fakeRunner{}
	facade := New(Options{Runtime: container.New(container.WithRunner(runner))})
	if err := applyPeer(facade, context.Background(), "peer", PeerOptions{AllowedIPs: []string{"10.0.0.2/32"}, PresharedKey: psk}); err != nil {
		t.Fatal(err)
	}
	if len(runner.argvs) != 1 {
		t.Fatalf("command count = %d, want only PSK shell command", len(runner.argvs))
	}
	argv := runner.argvs[0]
	if !reflect.DeepEqual(argv[:2], []string{"sh", "-ceu"}) {
		t.Fatalf("host shell argv = %#v", argv[:2])
	}
	if strings.Join(argv, " ") == "" || strings.Contains(strings.Join(argv, " "), "docker cp") || strings.Contains(strings.Join(argv, " "), "/tmp/") {
		t.Fatalf("unexpected command shape: %q", argv)
	}
	if strings.Contains(strings.Join(argv, " "), psk) {
		t.Fatalf("argv leaked PSK: %q", argv)
	}
	if got := string(runner.stdins[0]); got != psk+"\n" {
		t.Fatalf("stdin = %q, want PSK with newline", got)
	}
	script := argv[2]
	for _, required := range []string{
		"/dev/shm",
		"awk '$5 == \"/\" || $5 == \"/dev\" || $5 == \"/dev/shm\" { split($0, fields, \" - \"); split(fields[2], fs); visible_fstype = fs[1] } END { exit visible_fstype != \"tmpfs\" }' /proc/self/mountinfo",
		"PSK tmpfs unavailable: /dev/shm visible mount is not tmpfs; check /proc/self/mountinfo",
		"dir=$3",
		"/dev/shm/lazgate-awg-psk-[0-9a-f]*",
		"mkdir -m 700 \"$dir\"",
		"cleanup() {",
		"trap cleanup EXIT",
		"trap on_signal HUP INT TERM",
		"cat > \"$psk_path\"",
		"awg set \"$iface\" peer \"$public_key\" \"$@\" preshared-key \"$psk_path\"",
	} {
		if !strings.Contains(script, required) {
			t.Fatalf("script missing %q:\n%s", required, script)
		}
	}
	if strings.Contains(script, psk) {
		t.Fatalf("script leaked PSK: %s", script)
	}

}

func TestSetPeerDoesNotStartHostCleanupAfterPrimaryError(t *testing.T) {
	const psk = "super-secret-psk"
	runner := &fakeRunner{
		results: []container.Result{{Stderr: "set failed " + psk}},
		errs:    []error{errors.New("set failed " + psk)},
	}
	facade := New(Options{Runtime: container.New(container.WithRunner(runner))})
	err := applyPeer(facade, context.Background(), "peer", PeerOptions{PresharedKey: psk})
	if err == nil || !strings.Contains(err.Error(), "set failed") || strings.Contains(err.Error(), psk) {
		t.Fatalf("primary error was not preserved/redacted: %v", err)
	}
	if len(runner.argvs) != 1 {
		t.Fatalf("command count = %d, want no competing host cleanup", len(runner.argvs))
	}
}

func TestSetPeerPropagatesTmpfsAndAWGErrorsWithoutPSKLeak(t *testing.T) {
	const psk = "super-secret-psk"
	for _, name := range []string{"tmpfs unavailable", "awg failed"} {
		t.Run(name, func(t *testing.T) {
			runner := &fakeRunner{results: []container.Result{{Stderr: name + " " + psk}}, errs: []error{errors.New(name + " " + psk)}}
			facade := New(Options{Runtime: container.New(container.WithRunner(runner))})
			err := applyPeer(facade, context.Background(), "peer", PeerOptions{PresharedKey: psk})
			if err == nil || !strings.Contains(err.Error(), name) {
				t.Fatalf("err = %v", err)
			}
			if strings.Contains(err.Error(), psk) {
				t.Fatalf("error leaked PSK: %s", err)
			}
		})
	}
}

func TestPeerPublicKeyValidation(t *testing.T) {
	facade := New(Options{Runtime: container.New(container.WithRunner(&fakeRunner{}))})
	if err := applyPeer(facade, context.Background(), " ", PeerOptions{AllowedIPs: []string{"10.0.0.2/32"}}); err == nil {
		t.Fatal("expected empty public key error")
	}
	if err := facade.RemovePeer(context.Background(), "\t"); err == nil {
		t.Fatal("expected empty public key error")
	}
}

func TestSetPeerRejectsInvalidAllowedIPsBeforeRuntime(t *testing.T) {
	runner := &fakeRunner{}
	facade := New(Options{Runtime: container.New(container.WithRunner(runner))})
	err := applyPeer(facade, context.Background(), "peer", PeerOptions{AllowedIPs: []string{"not-cidr"}, PresharedKey: "super-secret-psk"})
	if err == nil || !strings.Contains(err.Error(), "invalid allowed ips") {
		t.Fatalf("err = %v", err)
	}
	if len(runner.argvs) != 0 {
		t.Fatalf("runtime was called: %#v", runner.argvs)
	}
}
