package operations

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/server/common/model"
)

type HandlerFunc func(context.Context, queue.Message) (Result, error)

func (f HandlerFunc) Handle(ctx context.Context, msg queue.Message) (Result, error) {
	return f(ctx, msg)
}

type testCompleter struct {
	calls   int
	message queue.Message
	result  Result
}

func (c *testCompleter) Complete(_ context.Context, m queue.Message, r Result) error {
	c.calls++
	c.message = m
	c.result = r
	return nil
}
func TestWorkerRequiresCompleter(t *testing.T) {
	if w, err := New(queue.NopStore{}, nil, queue.ServerActorID, nil); err == nil || w != nil {
		t.Fatal("missing completer accepted")
	}
	if w, err := New(nil, &testCompleter{}, queue.ServerActorID, nil); err == nil || w != nil {
		t.Fatal("missing queue accepted")
	}
}

func TestWorkerInterceptsWithoutExecutingOrChaining(t *testing.T) {
	for _, status := range []queue.Status{queue.StatusApplied, queue.StatusFailed} {
		t.Run(string(status), func(t *testing.T) {
			completer := &testCompleter{}
			worker, err := New(queue.NopStore{}, completer, queue.ServerActorID, nil)
			if err != nil {
				t.Fatal(err)
			}
			worker.Guard = func(context.Context, queue.Message) (*Result, error) { return &Result{Status: status}, nil }
			worker.Register("test", HandlerFunc(func(context.Context, queue.Message) (Result, error) {
				t.Fatal("remote handler invoked")
				return Result{}, nil
			}))
			worker.handle(context.Background(), queue.Message{Type: "test"})
			if completer.calls != 1 || completer.result.Status != status || len(completer.result.Next) != 0 {
				t.Fatal(completer)
			}
		})
	}
}
func TestWorkerCompletesSuccessAtomically(t *testing.T) {
	completer := &testCompleter{}
	worker, err := New(queue.NopStore{}, completer, queue.ServerActorID, nil)
	if err != nil {
		t.Fatal(err)
	}
	worker.Register("test", HandlerFunc(func(context.Context, queue.Message) (Result, error) {
		return Result{Next: []queue.Message{{ID: testID("next")}}, Events: []model.Event{{Type: "done"}}, Output: []byte("ok")}, nil
	}))
	worker.handle(context.Background(), queue.Message{ID: testID("current"), Type: "test"})
	if completer.calls != 1 || completer.message.ID != testID("current") || len(completer.result.Events) != 1 || len(completer.result.Next) != 1 || completer.result.Next[0].ActorID != queue.ServerActorID || completer.result.Next[0].Status != queue.StatusPending {
		t.Fatalf("completion: %+v", completer)
	}
}
func TestWorkerCompletesFailureWithRetryAndEvents(t *testing.T) {
	completer := &testCompleter{}
	worker, err := New(queue.NopStore{}, completer, queue.ServerActorID, nil)
	if err != nil {
		t.Fatal(err)
	}
	worker.Register("test", HandlerFunc(func(context.Context, queue.Message) (Result, error) {
		return Result{Events: []model.Event{{Type: "failed"}}}, errors.New("unavailable")
	}))
	worker.handle(context.Background(), queue.Message{ID: testID("current"), Type: "test"})
	if completer.calls != 1 || completer.result.Status != queue.StatusFailed || completer.result.RetryAt.IsZero() || string(completer.result.Output) != "unavailable" || len(completer.result.Events) != 1 {
		t.Fatalf("completion: %+v", completer)
	}
}

type cancellingCompleter struct {
	testCompleter
	requested bool
}

func (c *cancellingCompleter) InstallationCancelled(context.Context, util.UUID) (bool, error) {
	return c.requested, nil
}
func TestWorkerCancellationDoesNotChain(t *testing.T) {
	for _, before := range []bool{true, false} {
		complete := &cancellingCompleter{requested: before}
		worker, err := New(queue.NopStore{}, complete, queue.ServerActorID, nil)
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		worker.Register("installation", HandlerFunc(func(context.Context, queue.Message) (Result, error) {
			calls++
			complete.requested = true
			return Result{Next: []queue.Message{{ID: util.New()}}}, nil
		}))
		worker.handle(context.Background(), queue.Message{ID: util.New(), Type: "installation", Deadline: time.Now().Add(time.Minute)})
		if complete.result.OperationState != "cancelled" || len(complete.result.Next) != 0 || (calls == 0) != before {
			t.Fatal(complete.result, calls)
		}
	}
}

func TestWorkerPreservesCascadeSnapshot(t *testing.T) {
	for _, retry := range []util.UUID{{}, util.New()} {
		c := &testCompleter{}
		w, err := New(queue.NopStore{}, c, queue.ServerActorID, nil)
		if err != nil {
			t.Fatal(err)
		}
		p := CascadeUpdate{OperationID: util.New(), NodeID: util.New(), RetryID: retry, Snapshot: []byte(`{"State":{},"Sources":[]}`)}
		w.Register(CascadeCredentials, HandlerFunc(func(ctx context.Context, m queue.Message) (Result, error) {
			if provisioning.AcceptedSnapshot(ctx) != nil {
				t.Fatal("cascade restoration data treated as server facts")
			}
			return Result{Next: []queue.Message{p.Message(CascadeWaitCredentials)}}, nil
		}))
		w.handle(context.Background(), p.Message(CascadeCredentials))
		if len(c.result.Next) != 1 {
			t.Fatal("missing next stage")
		}
		var next CascadeUpdate
		if err := json.Unmarshal(c.result.Next[0].Payload, &next); err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(next.Snapshot, p.Snapshot) || next.RetryID != retry {
			t.Fatal("lost restoration data or retry ID")
		}
	}
}

func TestWorkerPropagatesServerFacts(t *testing.T) {
	c := &testCompleter{}
	w, err := New(queue.NopStore{}, c, queue.ServerActorID, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.Register("test", HandlerFunc(func(ctx context.Context, m queue.Message) (Result, error) {
		if s := provisioning.AcceptedSnapshot(ctx); s == nil || s.Host != "example.org" {
			t.Fatal("missing installation facts")
		}
		return Result{Next: []queue.Message{{Payload: []byte("{}")}}}, nil
	}))
	w.handle(context.Background(), queue.Message{Type: "test", Payload: []byte(`{"snapshot":{"host":"example.org"}}`)})
	var next BootstrapJob
	if err = json.Unmarshal(c.result.Next[0].Payload, &next); err != nil || next.Snapshot == nil || next.Snapshot.Host != "example.org" {
		t.Fatal("lost installation snapshot", err)
	}
}
