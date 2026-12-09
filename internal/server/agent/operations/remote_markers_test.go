package operations

import (
	"context"
	"errors"
	"io"
	"net"
	"strings"
	"syscall"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
)

type markerFixtureStore struct {
	provisioning.NodeSSHStore
	instance model.NodeInstance
}

func (s markerFixtureStore) GetActiveNodeInstance(util.UUID) (model.NodeInstance, error) {
	return s.instance, nil
}

type markerFixtureJournal struct{ op MarkerOperation }

func (j *markerFixtureJournal) MarkerOperation(context.Context, util.UUID) (MarkerOperation, error) {
	return j.op, nil
}

func TestWorkerRemoteMarkerControlsContinuationAndDurableFinish(t *testing.T) {
	ctx := context.Background()
	id, node := util.New(), util.New()
	journal := &markerFixtureJournal{op: MarkerOperation{ID: id, NodeID: node, Kind: "hysteria2.install", Initial: true, CanClaim: true}}
	owner := ""
	finished := false
	claims := 0
	finishes := 0
	markers := &RemoteMarkers{Journal: journal, Store: markerFixtureStore{instance: model.NodeInstance{Host: "192.0.2.1", SSHUser: "management", SSHKey: "key"}}}
	markers.Run = func(_ context.Context, _ provisioning.SSHConfig, script string) error {
		switch {
		case strings.Contains(script, "python3 - 'claim'"):
			claims++
			if owner != "" && owner != journal.op.ID.String() {
				return errors.New("different operation")
			}
			owner = journal.op.ID.String()
			return nil
		case strings.Contains(script, "python3 - 'probe'"):
			if owner == "" {
				return errMarkerAbsent
			}
			if owner != journal.op.ID.String() {
				return errors.New("different operation")
			}
			return nil
		case strings.Contains(script, "python3 - 'check'"):
			if owner != journal.op.ID.String() {
				return errors.New("missing or different operation")
			}
			return nil
		case strings.Contains(script, "python3 - 'finish'"):
			finishes++
			if finished {
				return nil
			}
			if owner != id.String() {
				return errors.New("different operation")
			}
			finished = true
			owner = ""
			return nil
		}
		return errors.New("unknown marker command")
	}
	complete := &testCompleter{}
	worker, err := New(queue.NopStore{}, complete, queue.ServerActorID, nil)
	if err != nil {
		t.Fatal(err)
	}
	worker.Markers = markers
	calls := 0
	fail := true
	worker.Register("hysteria.install.write_config", HandlerFunc(func(context.Context, queue.Message) (Result, error) {
		calls++
		if fail {
			return Result{Status: queue.StatusFailed}, nil
		}
		return Result{Status: queue.StatusApplied, PublicReason: "completed"}, nil
	}))
	worker.Register(FinishOperationMarker, markers)
	message := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.install.write_config", Payload: []byte(`{}`), Deadline: time.Now().Add(time.Minute)}
	worker.handle(ctx, message)
	if calls != 1 || claims != 1 || owner != id.String() {
		t.Fatal("initial marker missing", calls, claims, owner)
	}
	// A failed new admission cannot change the remote owner.
	journal.op.ID = util.New()
	worker.handle(ctx, message)
	if calls != 1 || owner != id.String() {
		t.Fatal("new request replaced old operation")
	}
	journal.op.ID = id
	journal.op.Initial = false
	journal.op.CanClaim = false
	fail = false
	worker.handle(ctx, message)
	if calls != 2 || len(complete.result.Next) != 1 || complete.result.Next[0].Type != FinishOperationMarker || finished {
		t.Fatal("result not checkpointed before finish", complete.result)
	}
	final := complete.result.Next[0]
	final.Deadline = message.Deadline
	worker.handle(ctx, final)
	if !finished || calls != 2 || complete.result.Status != queue.StatusApplied {
		t.Fatal("finalization replayed work")
	}
	// Lost rename ACK: retry just finalization, not the successful stage.
	worker.handle(ctx, final)
	if calls != 2 || finishes != 2 {
		t.Fatal("lost ACK repeated mutation")
	}
	// A continue command cannot create the missing marker again.
	worker.handle(ctx, message)
	if calls != 2 || claims != 1 || complete.result.Status != queue.StatusFailed {
		t.Fatal("missing marker recreated")
	}
}

func TestRemoteMarkersCheckAllRelatedNodes(t *testing.T) {
	id := util.New()
	j := &markerFixtureJournal{op: MarkerOperation{ID: id, NodeID: util.New(), Kind: "cascade.update", Nodes: []util.UUID{util.New()}}}
	// Two logical nodes sharing one address need only one physical marker check.
	count := 0
	r := &RemoteMarkers{Journal: j, Store: markerFixtureStore{instance: model.NodeInstance{Host: "192.0.2.2", SSHUser: "user", SSHKey: "key"}}, Run: func(context.Context, provisioning.SSHConfig, string) error { count++; return nil }}
	if _, err := r.Before(context.Background(), queue.Message{ID: util.New(), Payload: []byte(`{}`)}); err != nil || count != 1 {
		t.Fatal(count, err)
	}
}

func TestRepeatedCascadeReinstallationRetiresOriginalUpdate(t *testing.T) {
	original, current := util.New(), util.New()
	p := CascadeUpdate{OperationID: current, NodeID: util.New(), ReplacesKind: "cascade.reinstall", ReplacesOperationID: util.New(), ReplacedUpdates: []util.UUID{original}}
	journal := &markerFixtureJournal{op: MarkerOperation{ID: current, NodeID: p.NodeID, Kind: "cascade.reinstall"}}
	var scripts []string
	r := &RemoteMarkers{Journal: journal, Store: markerFixtureStore{instance: model.NodeInstance{Host: "192.0.2.1", SSHUser: "management", SSHKey: "key"}}, Run: func(_ context.Context, _ provisioning.SSHConfig, script string) error {
		scripts = append(scripts, script)
		return nil
	}}
	final, err := r.Finalize(context.Background(), p.Message(CascadeCleanup), Result{Status: queue.StatusApplied})
	if err != nil || len(final.Next) != 1 {
		t.Fatal(final, err)
	}
	_, err = r.Handle(context.Background(), final.Next[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(scripts) != 2 || !strings.Contains(scripts[0], "'retire'") || !strings.Contains(scripts[0], original.String()) || !strings.Contains(scripts[1], "'finish'") {
		t.Fatal("original update marker was not retired")
	}
}

func TestMarkerTransportFailureWaitsWithoutRunningHandler(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure error
		pending bool
	}{
		{"connection refused", &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}, true},
		{"lost connection", io.EOF, true},
		{"host trust", provisioning.ErrSSHTrust, false},
		{"authentication", errors.New("ssh: unable to authenticate"), false},
		{"ownership", errors.New("VPS operation ID differs"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			complete := &testCompleter{}
			worker, err := New(queue.NopStore{}, complete, queue.ServerActorID, nil)
			if err != nil {
				t.Fatal(err)
			}
			worker.Markers = &RemoteMarkers{Journal: &markerFixtureJournal{op: MarkerOperation{ID: util.New(), NodeID: util.New(), Kind: "amneziawg.install"}}, Store: markerFixtureStore{instance: model.NodeInstance{Host: "192.0.2.1", SSHUser: "management", SSHKey: "key"}}, Run: func(context.Context, provisioning.SSHConfig, string) error { return tc.failure }}
			called := false
			worker.Register("awg.install.prepare", HandlerFunc(func(context.Context, queue.Message) (Result, error) { called = true; return Result{}, nil }))
			worker.handle(context.Background(), queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "awg.install.prepare", Payload: []byte(`{}`), Deadline: time.Now().Add(time.Minute)})
			if called {
				t.Fatal("handler ran without verified marker")
			}
			if tc.pending {
				if complete.result.Status != queue.StatusPending || complete.result.RetryAt.IsZero() {
					t.Fatalf("lost retry: %+v", complete.result)
				}
			} else if complete.result.Status != queue.StatusFailed || !complete.result.RetryAt.IsZero() {
				t.Fatalf("unsafe retry: %+v", complete.result)
			}
		})
	}
}
