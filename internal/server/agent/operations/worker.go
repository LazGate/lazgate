package operations

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/diagnostics"
	"log/slog"
	"time"

	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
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
	ConfigurationEvidence map[string]any `json:"configuration_evidence,omitempty"`
	OperationState        string
	KeepOperationLock     bool
	PublicReason          string
	Status                transportstore.Status
	Output                []byte
	Next                  []transportstore.Message
	Events                []model.Event
	RetryAt               time.Time
}

type Completer interface {
	Complete(context.Context, transportstore.Message, Result) error
}

type Worker struct {
	Markers   *RemoteMarkers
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
	if fence, ok := w.completer.(interface {
		OperationMessageCurrent(context.Context, transportstore.Message) (bool, error)
	}); ok {
		current, err := fence.OperationMessageCurrent(ctx, msg)
		if err != nil {
			_ = w.store.MarkFailed(ctx, msg.ID, err.Error(), time.Now().Add(10*time.Second))
			return
		}
		if !current {
			_ = w.store.MarkFailed(ctx, msg.ID, "Operation was superseded", time.Time{})
			return
		}
	}
	handler := w.handlers[msg.Type]
	if handler == nil {
		_ = w.store.MarkFailed(ctx, msg.ID, "unknown message type", time.Time{})
		return
	}
	workCtx, cancel := context.WithDeadline(ctx, msg.Deadline)
	workCtx = provisioning.WithExecutionSecrets(workCtx, msg.Payload)
	var observation struct {
		OperationID util.UUID       `json:"operation_id"`
		RetryID     util.UUID       `json:"retry_id"`
		Snapshot    json.RawMessage `json:"snapshot"`
	}
	_ = json.Unmarshal(msg.Payload, &observation)
	workCtx = provisioning.WithStages(workCtx, observation.OperationID, observation.RetryID)
	dnsObservations := map[string]any{}
	workCtx = ddns.WithPlanObserver(workCtx, func(p ddns.PlanObservation) {
		dnsObservations["dns_plan."+p.Name] = map[string]any{"id": p.PlanID, "entry_id": p.EntryID, "entry_name": p.EntryName, "name": p.Name, "observed": addressRecords(p.Observed), "desired": addressRecords(p.Desired)}
	})
	workCtx = ddns.WithOperation(workCtx, observation.OperationID)
	workCtx = provisioning.WithCertificateRetry(workCtx, observation.RetryID)
	// The cascade owns its base64 restoration snapshot. Only an object can
	// carry installation facts. A failed pointer decode can leave an allocated
	// zero-value snapshot, so publish the value only after successful decoding.
	var snapshot *provisioning.ServerSnapshot
	if raw := observation.Snapshot; len(raw) > 0 && raw[0] == '{' {
		var facts provisioning.ServerSnapshot
		if json.Unmarshal(raw, &facts) == nil {
			snapshot = &facts
			workCtx = provisioning.WithServerSnapshot(workCtx, facts)
		}
	}
	if recorder, ok := w.completer.(provisioning.ActionRecorder); ok {
		workCtx = provisioning.WithActionRecorder(workCtx, recorder, msg.ID, msg.Type)
	}
	var result Result
	var err error
	var intercepted *Result
	if w.Guard != nil {
		intercepted, err = w.Guard(workCtx, msg)
	}
	if control, ok := w.completer.(InstallationCancellation); ok && err == nil {
		var requested bool
		requested, err = control.InstallationCancelled(workCtx, msg.ID)
		if requested {
			r := Result{Status: transportstore.StatusFailed, OperationState: "cancelled", PublicReason: "Installation cancelled"}
			if h, ok := handler.(CancellationHandler); ok {
				r, err = h.HandleCancellation(workCtx, msg)
			}
			intercepted = &r
		}
	}
	if err == nil && intercepted == nil && w.Markers != nil {
		var markerErr error
		workCtx, markerErr = w.Markers.Before(workCtx, msg)
		if markerErr != nil {
			r := Result{Status: transportstore.StatusFailed, PublicReason: diagnostics.Text(markerErr.Error())}
			if provisioning.IsTransientSSHError(markerErr) {
				r.Status = transportstore.StatusPending
				r.RetryAt = time.Now().UTC().Add(10 * time.Second)
				r.PublicReason = "Связь с VPS недоступна; проверка маркера будет повторена через 10 секунд. Результат удалённого этапа пока неизвестен."
			}
			intercepted = &r
		}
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
	observedEvidence := result.ConfigurationEvidence
	if control, ok := w.completer.(InstallationCancellation); ok && intercepted == nil {
		requested, checkErr := control.InstallationCancelled(ctx, msg.ID)
		if checkErr != nil {
			err = checkErr
		} else if requested {
			result = Result{Status: transportstore.StatusFailed, OperationState: "cancelled", PublicReason: "Installation cancelled"}
			err = nil
			if h, ok := handler.(CancellationHandler); ok {
				result, err = h.HandleCancellation(workCtx, msg)
			}
		}
	}
	if reason := provisioning.StagePending(workCtx); reason != "" && intercepted == nil && result.OperationState != "cancelled" {
		result = Result{Status: transportstore.StatusPending, RetryAt: time.Now().Add(provisioning.StageObservationDelay(workCtx)), PublicReason: reason}
		err = nil
	}
	if len(observedEvidence) > 0 && result.ConfigurationEvidence == nil {
		result.ConfigurationEvidence = observedEvidence
	}
	if err == nil && intercepted == nil && w.Markers != nil {
		result, err = w.Markers.Finalize(workCtx, msg, result)
	}
	if len(dnsObservations) > 0 {
		if result.ConfigurationEvidence == nil {
			result.ConfigurationEvidence = map[string]any{}
		}
		for key, value := range dnsObservations {
			result.ConfigurationEvidence[key] = value
		}
	}

	cancel()
	if err != nil {
		retryAt := result.RetryAt
		var providerError *ddns.ProviderError
		if errors.As(err, &providerError) && providerError.RetryAt.After(retryAt) {
			retryAt = providerError.RetryAt
		}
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
	if msg.Type == InstallSystem {
		var system InstallSystemState
		if json.Unmarshal(msg.Payload, &system) == nil && system.Upgrade && snapshot != nil {
			for i := range snapshot.Facts {
				snapshot.Facts[i].Status = provisioning.FactStale
			}
		}
	}
	for i := range result.Next {
		if snapshot != nil || !observation.RetryID.IsZero() {
			var envelope map[string]json.RawMessage
			if json.Unmarshal(result.Next[i].Payload, &envelope) == nil && envelope != nil {
				if existing := envelope["snapshot"]; snapshot != nil && (len(existing) == 0 || existing[0] == '{' || string(existing) == "null") {
					envelope["snapshot"], _ = json.Marshal(snapshot)
				}
				if !observation.RetryID.IsZero() {
					envelope["retry_id"], _ = json.Marshal(observation.RetryID)
				}
				result.Next[i].Payload, _ = json.Marshal(envelope)
			}
		}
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
