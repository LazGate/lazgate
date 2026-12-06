package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"laz/internal/common/diagnostics"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/updates"
)

const ReleaseResume = "release.resume"

const ReleaseLaunch = "release.launch"
const ReleaseNotStarted = "release.not_started"
const ReleaseObserve = "release.observe"
const ReleaseConfirm = "release.confirm"
const ReleaseAck = "release.ack"

const releaseConfirmationAttempts = 3

type ReleaseUpdate struct {
	ExecutorVersion int          `json:"executor_version,omitempty"`
	RetryID         util.UUID    `json:"retry_id,omitempty"`
	ConfirmAttempts int          `json:"confirm_attempts,omitempty"`
	ConfirmError    string       `json:"confirm_error,omitempty"`
	OperationID     util.UUID    `json:"operation_id"`
	NodeID          util.UUID    `json:"node_id"`
	Plan            updates.Plan `json:"plan"`
	StartedAt       time.Time    `json:"started_at"`
	Base            string       `json:"base"`
}

func (p ReleaseUpdate) Message(kind string) queue.Message {
	raw, _ := json.Marshal(p)
	return queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: kind, Payload: raw, Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: p.StartedAt}
}

type ReleaseUpdateHandler struct {
	Service *updates.Service
	Journal provisioning.ActionRecorder
}

func (h ReleaseUpdateHandler) Handle(ctx context.Context, m queue.Message) (Result, error) {
	var p ReleaseUpdate
	if e := json.Unmarshal(m.Payload, &p); e != nil || p.OperationID.IsZero() || p.Plan.ID != p.OperationID {
		return Result{Status: queue.StatusFailed, PublicReason: "Invalid release update state"}, nil
	}
	next := func(kind string, delay time.Duration) Result {
		msg := p.Message(kind)
		msg.AvailableAt = time.Now().Add(delay)
		return Result{Status: queue.StatusApplied, Next: []queue.Message{msg}}
	}
	fail := func(e error) Result {
		return Result{Status: queue.StatusFailed, KeepOperationLock: true, PublicReason: diagnostics.Text(e.Error())}
	}
	control := func(action string, through ...int64) (string, error) {
		if p.NodeID.IsZero() {
			if p.ExecutorVersion >= 2 && action != "observe" && action != "journal-ack" {
				return updates.LocalAttemptCall(ctx, p.OperationID, p.RetryID, action)
			}
			return updates.LocalCall(ctx, action, nil, p.OperationID, through...)
		}
		script, e := updates.ControlScript(p.OperationID, action, through...)
		if p.ExecutorVersion >= 2 && action != "observe" && action != "journal-ack" {
			script, e = updates.AttemptControlScript(p.OperationID, p.RetryID, action)
		}
		if e != nil {
			return "", e
		}
		if action == "observe" || action == "journal-ack" {
			return h.Service.Run(provisioning.ObservationContext(ctx), p.NodeID, script)
		}
		return h.Service.Run(ctx, p.NodeID, script)
	}
	waitForDelivery := func(reason string, err error) Result {
		return Result{Status: queue.StatusPending, RetryAt: time.Now().Add(10 * time.Second), PublicReason: diagnostics.Text(reason + ": " + err.Error())}
	}
	confirmationFailure := func() Result {
		if p.ConfirmError == "" {
			p.ConfirmError = "Release confirmation exceeded its two-hour deadline"
		}
		if _, err := control("fail-confirmation"); err != nil {
			return waitForDelivery("Waiting to deliver finalization failure; "+p.ConfirmError, err)
		}
		// Observe again: a previously dispatched confirm may have succeeded
		// while the failure request waited for the host lock.
		r := next(ReleaseObserve, 0)
		r.PublicReason = p.ConfirmError
		return r
	}
	confirmationExpired := func() bool {
		return p.ConfirmAttempts >= releaseConfirmationAttempts || time.Since(p.StartedAt) >= 2*time.Hour
	}
	switch m.Type {
	case ReleaseNotStarted:
		return fail(fmt.Errorf("No executor was launched; correct the cause and continue to retry preparation")), nil
	case ReleaseResume:
		var e error
		if p.RetryID.IsZero() {
			return fail(fmt.Errorf("missing explicit release attempt")), nil
		}
		if p.NodeID.IsZero() {
			_, e = updates.LocalResume(ctx, p.OperationID, p.RetryID)
		} else {
			var script string
			script, e = updates.ResumeScript(p.OperationID, p.RetryID)
			if e == nil {
				_, e = h.Service.Run(ctx, p.NodeID, script)
			}
		}
		// Always reconcile a lost ACK; delivery cannot authorize a second attempt.
		r := next(ReleaseObserve, 2*time.Second)
		if e != nil {
			r.PublicReason = diagnostics.Text(e.Error())
		}
		return r, nil
	case ReleaseLaunch:
		var e error
		if p.NodeID.IsZero() {
			_, e = updates.LocalCall(ctx, "launch", &p.Plan, p.OperationID)
		} else {
			var script string
			script, e = updates.LaunchScript(p.Plan, p.Base)
			if e == nil {
				_, e = h.Service.Run(ctx, p.NodeID, script)
			}
		}
		// Even an ambiguous SSH outcome advances to observation. Queue redelivery of
		// this message is safe: remote launch can only observe an existing intent.
		r := next(ReleaseObserve, 2*time.Second)
		if e != nil {
			r.PublicReason = diagnostics.Text("Launch acknowledgement unavailable; observing saved host state: " + e.Error())
		}
		return r, nil
	case ReleaseObserve:
		raw, e := control("observe")
		if e != nil {
			return Result{Status: queue.StatusPending, RetryAt: time.Now().Add(10 * time.Second), PublicReason: diagnostics.Text("Waiting to observe the existing executor; no actions are restarted: " + e.Error())}, nil
		}

		var state struct {
			State   string                    `json:"state"`
			Error   string                    `json:"error"`
			Actions []provisioning.Action     `json:"actions"`
			Journal *provisioning.ActionBatch `json:"journal"`
		}
		if e = json.Unmarshal([]byte(raw), &state); e != nil {
			return fail(e), nil
		}
		if state.State == "not_started" {
			return next(ReleaseNotStarted, 0), nil
		}
		if state.State == "inspection_required" {
			return fail(fmt.Errorf("%s", state.Error)), nil
		}
		if state.State == "starting" {
			return Result{Status: queue.StatusPending, RetryAt: time.Now().Add(10 * time.Second), PublicReason: state.Error}, nil
		}
		if h.Journal == nil {
			return fail(fmt.Errorf("update action journal unavailable")), nil
		}
		// HostID remains in the immutable inventory; Host is the executor address.
		host := ""
		if p.NodeID.IsZero() {
			host = "localhost"
		} else if h.Service.Store != nil {
			if instance, err := h.Service.Store.GetActiveNodeInstance(p.NodeID); err == nil {
				host = instance.Host
			}
		}
		for _, a := range state.Actions {
			a.Host = host
			a.Command = diagnostics.Text(a.Command)
			a.Output = diagnostics.Output(a.Output)
			if e = h.Journal.RecordAction(ctx, m.ID, a); e != nil {
				return Result{}, e
			}
		}
		if state.Journal != nil && len(state.Journal.Events) > 0 {
			recorder, ok := h.Journal.(provisioning.ActionBatchRecorder)
			if !ok {
				return Result{}, fmt.Errorf("durable journal import unavailable")
			}
			for i := range state.Journal.Events {
				a := &state.Journal.Events[i].Action
				a.Host = host
				a.Command = diagnostics.Text(a.Command)
				a.Output = diagnostics.Output(a.Output)
			}
			if e = recorder.RecordActionBatch(ctx, m.ID, p.OperationID, *state.Journal); e != nil {
				return Result{}, e
			}
			if _, e = control("journal-ack", state.Journal.Through); e != nil {
				return Result{}, e
			}
			// Re-observe even on the last page: execution may have appended
			// evidence while this page was being committed or acknowledged.
			return Result{Status: queue.StatusPending, RetryAt: time.Now(), PublicReason: "Importing executor journal"}, nil
		}
		switch state.State {
		case "prepared", "resuming", "running":
			return Result{Status: queue.StatusPending, RetryAt: time.Now().Add(5 * time.Second), PublicReason: "Observing the existing host executor"}, nil
		case "awaiting_confirmation":
			if confirmationExpired() {
				return confirmationFailure(), nil
			}
			if e = h.Service.Ready(ctx, p.Plan, p.StartedAt); e != nil {

				r := Result{Status: queue.StatusPending, RetryAt: time.Now().Add(5 * time.Second), PublicReason: e.Error()}
				action := provisioning.Action{ID: p.OperationID.Derive("release/readiness/" + p.RetryID.String()), Kind: "wait", Name: "Wait for expected agent versions and configuration confirmation", Step: ReleaseObserve, Executor: "LazGate", State: "waiting", StartedAtMS: p.StartedAt.UnixMilli(), Output: diagnostics.Text(e.Error())}
				if err := h.Journal.RecordAction(ctx, m.ID, action); err != nil {
					return Result{}, err
				}
				return r, nil
			}
			action := provisioning.Action{ID: p.OperationID.Derive("release/readiness/" + p.RetryID.String()), Kind: "wait", Name: "Expected versions and configuration confirmed", Step: ReleaseObserve, Executor: "LazGate", State: "done", StartedAtMS: p.StartedAt.UnixMilli(), FinishedAtMS: time.Now().UnixMilli()}
			if err := h.Journal.RecordAction(ctx, m.ID, action); err != nil {
				return Result{}, err
			}
			return next(ReleaseConfirm, 0), nil
		case "not_started":
			return Result{Status: queue.StatusFailed, PublicReason: state.Error}, nil
		case "success":
			return next(ReleaseAck, 0), nil
		default:
			if _, e := control("receipt"); e != nil {
				return waitForDelivery("Waiting to acknowledge failed executor; "+p.ConfirmError, e), nil
			}
			return fail(fmt.Errorf("%s: %s; %s", state.State, state.Error, p.ConfirmError)), nil
		}
	case ReleaseConfirm:
		if confirmationExpired() {
			return next(ReleaseObserve, 0), nil
		}
		p.ConfirmAttempts++
		e := h.Service.Ready(ctx, p.Plan, p.StartedAt)
		if e == nil {
			_, e = control("confirm")
		}
		if e != nil {
			p.ConfirmError = diagnostics.Text(e.Error())
			if h.Journal != nil {
				a := provisioning.Action{ID: p.OperationID.Derive(fmt.Sprintf("release/finalization/%s/%d", p.RetryID.String(), p.ConfirmAttempts)), Kind: "wait", Name: "Finalize release", Step: ReleaseConfirm, Executor: "LazGate", State: "failed", StartedAtMS: time.Now().UnixMilli(), FinishedAtMS: time.Now().UnixMilli(), Output: p.ConfirmError}
				if err := h.Journal.RecordAction(ctx, m.ID, a); err != nil {
					return Result{}, err
				}
			}
			r := next(ReleaseObserve, 5*time.Second)
			r.PublicReason = p.ConfirmError
			return r, nil
		}
		return next(ReleaseAck, 0), nil
	case ReleaseAck:
		if _, e := control("ack"); e != nil {
			return waitForDelivery("Waiting to acknowledge successful executor", e), nil
		}
		return Result{Status: queue.StatusApplied, PublicReason: "All installed components verified; release update completed"}, nil
	}
	return fail(fmt.Errorf("unknown release step")), nil
}
