package operations

import (
	"context"
	"errors"
	"laz/internal/common/util"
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
