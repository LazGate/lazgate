package operations

import (
	"context"
	"errors"
	"laz/internal/common/diagnostics"
	"log/slog"
	"time"

	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/problems"
	"laz/internal/server/common/tasks"
)

type Handler interface {
	Handle(context.Context, transportstore.Message) (Result, error)
}

// StoredCompletion finalizes canonical state without inventing a remote ACK.
// It is invoked only when the common execution policy skips delivery.
type StoredCompletion interface {
	CompleteWithoutDelivery(context.Context, transportstore.Message) error
}

type Result struct {
	OperationState    string
	KeepOperationLock bool
	PublicReason      string
	Status            transportstore.Status
	Output            []byte
	Next              []transportstore.Message
	Events            []model.Event
	RetryAt           time.Time
}

type Completer interface {
	Complete(context.Context, transportstore.Message, Result) error
}

type Worker struct {
	Guard     func(context.Context, transportstore.Message) (*Result, error)
	Problems  problems.Store
	Reconcile func(context.Context) error
	store     transportstore.Store
	completer Completer
	actorID   util.UUID
	handlers  map[string]Handler
	logger    *slog.Logger
}

func New(store transportstore.Store, completer Completer, actorID util.UUID, logger *slog.Logger) (*Worker, error) {
	if store == nil {
		return nil, errors.New("worker transport store is required")
	}
	if completer == nil {
		return nil, errors.New("worker completer is required")
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &Worker{store: store, completer: completer, actorID: actorID, handlers: map[string]Handler{}, logger: logger}, nil
}

func (w *Worker) Register(typ string, handler Handler) {
	w.handlers[typ] = handler
}

func (w *Worker) Run(ctx context.Context) {
	w.run(ctx, 30*time.Second)
}

func (w *Worker) run(ctx context.Context, safetyPoll time.Duration) {
	tracker := tasks.FromContext(ctx)
	schedule, _ := w.store.(transportstore.OutboxSchedule)
	var wake <-chan struct{}
	if schedule != nil {
		wake = schedule.OutboxWakeup()
	}
	for ctx.Err() == nil {
		// Drain before reading the DB: commits during/after the read leave a wakeup.
		select {
		case <-wake:
		default:
		}
		tracker.Begin(tasks.Queue)
		n, err := w.runOnce(ctx)
		problems.Task(ctx, w.Problems, "queue_worker", err)
		if ctx.Err() != nil {
			tracker.End(tasks.Queue, ctx.Err())
			return
		}
		if err == nil && n > 0 {
			tracker.End(tasks.Queue, nil)
			tracker.Schedule(tasks.Queue, time.Now())
			continue
		}
		delay := safetyPoll
		if err == nil && schedule != nil {
			var next time.Time
			next, err = schedule.NextOutboxWake(ctx, w.actorID, ExpirationPolicy())
			if err == nil && !next.IsZero() {
				delay = min(delay, max(0, time.Until(next)))
			}
		}
		if err != nil {
			w.logger.Warn("check outbox schedule failed", "error", err)
			problems.Task(ctx, w.Problems, "queue_schedule", err)
			delay = min(safetyPoll, time.Second)
		}
		if err == nil {
			problems.Task(ctx, w.Problems, "queue_schedule", nil)
		}
		tracker.End(tasks.Queue, err)
		tracker.Schedule(tasks.Queue, time.Now().Add(delay))
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}

func (w *Worker) runOnce(ctx context.Context) (int, error) {
	if w.Reconcile != nil {
		if err := w.Reconcile(ctx); err != nil {
			return 0, err
		}
	}
	if err := w.store.RequeueExpiredLeases(ctx, w.actorID, ExpirationPolicy()); err != nil {
		return 0, err
	}
	messages, err := w.store.LeasePending(ctx, w.actorID, 10, 30*time.Second, ExpirationPolicy())
	if err != nil {
		return 0, err
	}
	for _, msg := range messages {
		w.handle(ctx, msg)
	}
	return len(messages), nil
}

func (w *Worker) handle(ctx context.Context, msg transportstore.Message) {
	handler := w.handlers[msg.Type]
	if handler == nil {
		_ = w.store.MarkFailed(ctx, msg.ID, "unknown message type", time.Time{})
		return
	}
	workCtx, cancel := context.WithDeadline(ctx, msg.Deadline)
	var result Result
	var err error
	var intercepted *Result
	if w.Guard != nil {
		intercepted, err = w.Guard(workCtx, msg)
	}
	if err == nil && intercepted == nil {
		result, err = handler.Handle(workCtx, msg)
	} else if intercepted != nil {
		result = *intercepted
		if result.Status == transportstore.StatusApplied {
			if stored, ok := handler.(StoredCompletion); ok {
				err = stored.CompleteWithoutDelivery(workCtx, msg)
			}
		}
	}
	cancel()
	if err != nil {
		retryAt := result.RetryAt
		if retryAt.IsZero() {
			retryAt = time.Now().UTC().Add(10 * time.Second)
		}
		result.Status = transportstore.StatusFailed
		result.RetryAt = retryAt
		result.Output = []byte(diagnostics.Text(err.Error()))
		if completeErr := w.completer.Complete(ctx, msg, result); completeErr != nil {
			problems.Task(ctx, w.Problems, "queue_completion", completeErr)
			_ = w.store.MarkFailed(ctx, msg.ID, completeErr.Error(), time.Now().UTC().Add(10*time.Second))
		} else {
			problems.Task(ctx, w.Problems, "queue_completion", nil)
		}
		return
	}
	for i := range result.Next {
		if result.Next[i].ActorID.IsZero() {
			result.Next[i].ActorID = w.actorID
		}
		if result.Next[i].Status == "" {
			result.Next[i].Status = transportstore.StatusPending
		}
		if result.Next[i].AvailableAt.IsZero() {
			result.Next[i].AvailableAt = time.Now().UTC()
		}
	}
	if err := w.completer.Complete(ctx, msg, result); err != nil {
		problems.Task(ctx, w.Problems, "queue_completion", err)
		_ = w.store.MarkFailed(ctx, msg.ID, err.Error(), time.Now().UTC().Add(10*time.Second))
	} else {
		problems.Task(ctx, w.Problems, "queue_completion", nil)
	}
}
