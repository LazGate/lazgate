package operations

import (
	"context"
	"sync"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
)

type scheduledStore struct {
	queue.NopStore
	mu         sync.Mutex
	wake       chan struct{}
	queried    chan struct{}
	items      []queue.Message
	leases     int
	afterQuery func()
}

func (s *scheduledStore) OutboxWakeup() <-chan struct{} { return s.wake }
func (s *scheduledStore) add(at time.Time, notify bool) util.UUID {
	m := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "test", AvailableAt: at, ExpirationBase: time.Now()}
	s.mu.Lock()
	s.items = append(s.items, m)
	s.mu.Unlock()
	if notify {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
	return m.ID
}
func (s *scheduledStore) LeasePending(_ context.Context, _ util.UUID, limit int, _ time.Duration, _ queue.ExpirationPolicy) ([]queue.Message, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.leases++
	var ready, later []queue.Message
	for _, m := range s.items {
		if !m.AvailableAt.After(time.Now()) && len(ready) < limit {
			ready = append(ready, m)
		} else {
			later = append(later, m)
		}
	}
	s.items = later
	return ready, nil
}
func (s *scheduledStore) NextOutboxWake(context.Context, util.UUID, queue.ExpirationPolicy) (time.Time, error) {
	s.mu.Lock()
	var next time.Time
	for _, m := range s.items {
		if next.IsZero() || m.AvailableAt.Before(next) {
			next = m.AvailableAt
		}
	}
	hook := s.afterQuery
	s.afterQuery = nil
	s.mu.Unlock()
	if hook != nil {
		hook()
	}
	select {
	case s.queried <- struct{}{}:
	default:
	}
	return next, nil
}

type scheduledCompleter struct{}

func (scheduledCompleter) Complete(context.Context, queue.Message, Result) error { return nil }

func startScheduledWorker(t *testing.T, st *scheduledStore, poll time.Duration) <-chan util.UUID {
	t.Helper()
	w, err := New(st, scheduledCompleter{}, queue.ServerActorID, nil)
	if err != nil {
		t.Fatal(err)
	}
	processed := make(chan util.UUID, 100)
	w.Register("test", HandlerFunc(func(_ context.Context, m queue.Message) (Result, error) { processed <- m.ID; return Result{}, nil }))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); w.run(ctx, poll) }()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("worker did not stop")
		}
	})
	return processed
}
func newScheduledStore() *scheduledStore {
	return &scheduledStore{wake: make(chan struct{}, 1), queried: make(chan struct{}, 1)}
}
func awaitQuery(t *testing.T, st *scheduledStore) {
	t.Helper()
	select {
	case <-st.queried:
	case <-time.After(time.Second):
		t.Fatal("worker did not check schedule")
	}
}
func awaitMessage(t *testing.T, processed <-chan util.UUID, expected util.UUID) {
	t.Helper()
	select {
	case id := <-processed:
		if id != expected {
			t.Fatalf("got %s want %s", id, expected)
		}
	case <-time.After(time.Second):
		t.Fatal("worker did not process ready message")
	}
}

func TestWorkerStartupDrainsBatchesWithoutPollingDelay(t *testing.T) {
	st := newScheduledStore()
	var ids []util.UUID
	for range 25 {
		ids = append(ids, st.add(time.Now(), false))
	}
	processed := startScheduledWorker(t, st, time.Hour)
	for _, id := range ids {
		awaitMessage(t, processed, id)
	}
	awaitQuery(t, st)
	st.mu.Lock()
	calls := st.leases
	st.mu.Unlock()
	if calls != 4 {
		t.Fatalf("expected three batches and empty read, got %d", calls)
	}
}
func TestWorkerWakeupInterruptsLaterDeadline(t *testing.T) {
	st := newScheduledStore()
	st.add(time.Now().Add(time.Hour), false)
	processed := startScheduledWorker(t, st, time.Hour)
	awaitQuery(t, st)
	id := st.add(time.Now(), true)
	awaitMessage(t, processed, id)
}
func TestWorkerDeadlineRunsWithoutSignal(t *testing.T) {
	st := newScheduledStore()
	at := time.Now().Add(80 * time.Millisecond)
	id := st.add(at, false)
	processed := startScheduledWorker(t, st, time.Hour)
	awaitMessage(t, processed, id)
	if time.Now().Before(at) {
		t.Fatal("processed before available_at")
	}
}
func TestWorkerSafetyPollRecoversLostSignal(t *testing.T) {
	st := newScheduledStore()
	processed := startScheduledWorker(t, st, 30*time.Millisecond)
	awaitQuery(t, st)
	id := st.add(time.Now(), false)
	awaitMessage(t, processed, id)
}
func TestWorkerCommitBetweenScheduleReadAndWait(t *testing.T) {
	st := newScheduledStore()
	added := make(chan util.UUID, 1)
	st.afterQuery = func() { added <- st.add(time.Now(), true) }
	processed := startScheduledWorker(t, st, time.Hour)
	select {
	case id := <-added:
		awaitMessage(t, processed, id)
	case <-time.After(time.Second):
		t.Fatal("schedule hook not called")
	}
}
func TestWorkerEmptyQueueSleeps(t *testing.T) {
	st := newScheduledStore()
	startScheduledWorker(t, st, time.Hour)
	awaitQuery(t, st)
	time.Sleep(50 * time.Millisecond)
	st.mu.Lock()
	calls := st.leases
	st.mu.Unlock()
	if calls != 1 {
		t.Fatalf("empty queue polled %d times", calls)
	}
}
