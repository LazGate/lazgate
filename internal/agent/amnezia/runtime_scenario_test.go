package amnezia

import (
	"context"
	"errors"
	"laz/internal/agent/amnezia/native"
	command "laz/internal/agent/common/command"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRestartRestoresDesiredSnapshotOnlyAfterServiceRestart(t *testing.T) {
	for _, failRestart := range []bool{false, true} {
		path := snapshotFixture(t)
		runner := &fakeRunner{}
		if failRestart {
			runner.errs = []error{errors.New("restart failed")}
		}
		vpn := newTestVPN(native.Options{ConfigPath: path, Runtime: command.New(command.WithRunner(runner))})
		err := vpn.Restart(context.Background())
		if (err != nil) != failRestart {
			t.Fatal(err)
		}
		want := 1
		if !failRestart {
			want = 2
		}
		if len(runner.argvs) != want || !slices.Contains(runner.argvs[0], "restart") {
			t.Fatalf("wrong restart sequence: %v", runner.argvs)
		}
		if !failRestart && !slices.Contains(runner.argvs[1], "syncconf") {
			t.Fatal("desired peers were not restored")
		}
	}
}

type blockingRunner struct{ entered, release chan struct{} }

func (r *blockingRunner) Run(ctx context.Context, argv []string, _ []byte, _ int) (command.Result, error) {
	if slices.Contains(argv, "restart") {
		close(r.entered)
		select {
		case <-r.release:
		case <-ctx.Done():
			return command.Result{}, ctx.Err()
		}
		return command.Result{}, errors.New("restart failed")
	}
	return command.Result{}, nil
}
func TestRestartSerializesCredentialMutation(t *testing.T) {
	path := snapshotFixture(t)
	runner := &blockingRunner{entered: make(chan struct{}), release: make(chan struct{})}
	vpn := newTestVPN(native.Options{ConfigPath: path, Runtime: command.New(command.WithRunner(runner))})
	restarted := make(chan error, 1)
	go func() { restarted <- vpn.Restart(context.Background()) }()
	<-runner.entered
	before := readSnapshot(t, path)
	removed := make(chan error, 1)
	go func() { removed <- vpn.RemovePeer(context.Background(), "old-peer") }()
	select {
	case err := <-removed:
		close(runner.release)
		<-restarted
		t.Fatalf("peer mutation interleaved with restart: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if readSnapshot(t, path) != before {
		close(runner.release)
		<-restarted
		<-removed
		t.Fatal("desired state changed during restart")
	}
	close(runner.release)
	if err := <-restarted; err == nil {
		t.Fatal("lost restart failure")
	}
	if err := <-removed; err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readSnapshot(t, path), "old-peer") {
		t.Fatal("waiting deletion was not applied")
	}
}
