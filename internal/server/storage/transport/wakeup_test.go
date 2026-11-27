package transport

import (
	"context"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	workqueue "laz/internal/server/agent/operations"
)

type testHandlerFunc func(context.Context, queue.Message) (workqueue.Result, error)

func (f testHandlerFunc) Handle(ctx context.Context, msg queue.Message) (workqueue.Result, error) {
	return f(ctx, msg)
}

func drainWake(ch <-chan struct{}) {
	select {
	case <-ch:
	default:
	}
}
func requireWake(t *testing.T, ch <-chan struct{}) {
	t.Helper()
	select {
	case <-ch:
	default:
		t.Fatal("committed outbox change did not wake worker")
	}
}

func TestCompletionNotifiesOnlyAfterSuccessfulCommit(t *testing.T) {
	ctx := context.Background()
	raw, st := newTestStores(t)
	msg := enqueueAndLease(t, ctx, raw, "wake-current")
	drainWake(raw.OutboxWakeup())
	next := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "next", AvailableAt: time.Now().Add(time.Second)}
	if err := st.Complete(ctx, msg, workqueue.Result{Next: []queue.Message{next}}); err == nil {
		t.Fatal("missing expiry accepted")
	}
	select {
	case <-raw.OutboxWakeup():
		t.Fatal("rollback notified worker")
	default:
	}
	next.ExpirationBase = time.Now()
	if err := st.Complete(ctx, msg, workqueue.Result{Next: []queue.Message{next}}); err != nil {
		t.Fatal(err)
	}
	requireWake(t, raw.OutboxWakeup())
	var count int
	if err := raw.DB().QueryRow("select count(*) from transport_outbox_messages where id=?", next.ID).Scan(&count); err != nil || count != 1 {
		t.Fatalf("notification preceded visibility: %d, %v", count, err)
	}
}

type wakingCompleter struct {
	st   *Store
	done chan string
}

func (c wakingCompleter) Complete(ctx context.Context, m queue.Message, r workqueue.Result) error {
	if err := c.st.Complete(ctx, m, r); err != nil {
		return err
	}
	c.done <- m.Type
	return nil
}

func TestOperationWakesSleepingWorkerAndSchedulesNextStep(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	raw, st := newTestStores(t)
	completed := make(chan string, 4)
	w, err := workqueue.New(raw, wakingCompleter{st, completed}, queue.ServerActorID, nil)
	if err != nil {
		t.Fatal(err)
	}
	nextID := util.New()
	w.Register("step1", testHandlerFunc(func(context.Context, queue.Message) (workqueue.Result, error) {
		return workqueue.Result{Next: []queue.Message{{ID: nextID, Type: "step2", AvailableAt: time.Now().Add(60 * time.Millisecond), ExpirationBase: time.Now()}}}, nil
	}))
	w.Register("step2", testHandlerFunc(func(context.Context, queue.Message) (workqueue.Result, error) {
		return workqueue.Result{OperationState: "done"}, nil
	}))
	stopped := make(chan struct{})
	go func() { defer close(stopped); w.Run(ctx) }()
	defer func() { cancel(); <-stopped }()
	// Let the initial empty pass enter its 30-second safety wait.
	time.Sleep(50 * time.Millisecond)
	opID, nodeID := util.New(), util.New()
	first := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "step1", ExpirationBase: time.Now()}
	if err := st.StartOperation(ctx, workqueue.Operation{ID: opID, NodeID: nodeID, Kind: "hysteria2.restart", Initiator: util.New()}, "node:"+nodeID.String(), first); err != nil {
		t.Fatal(err)
	}
	for _, step := range []string{"step1", "step2"} {
		select {
		case got := <-completed:
			if got != step {
				t.Fatalf("got %s want %s", got, step)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("worker did not run %s promptly", step)
		}
	}
}

func TestPendingCompletionWakesForRetry(t *testing.T) {
	ctx := context.Background()
	raw, st := newTestStores(t)
	msg := enqueueAndLease(t, ctx, raw, "wake-retry")
	drainWake(raw.OutboxWakeup())
	retry := time.Now().Add(time.Second).Truncate(time.Millisecond)
	if err := st.Complete(ctx, msg, workqueue.Result{Status: queue.StatusPending, RetryAt: retry}); err != nil {
		t.Fatal(err)
	}
	requireWake(t, raw.OutboxWakeup())
	next, err := raw.NextOutboxWake(ctx, queue.ServerActorID, workqueue.ExpirationPolicy())
	if err != nil || !next.Equal(retry) {
		t.Fatalf("retry deadline %v, want %v: %v", next, retry, err)
	}
}
