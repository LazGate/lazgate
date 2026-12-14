package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"reflect"
	"slices"
	"time"

	"laz/internal/common/diagnostics"
	"laz/internal/common/firewall"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/updates"
)

const ReleaseResume = "release.resume"

const ReleaseAdmission = "release.admission"

const ReleaseFirewall = "release.ufw"
const ReleaseLaunch = "release.launch"
const ReleaseNotStarted = "release.not_started"
const ReleaseObserve = "release.observe"
const ReleaseConfirm = "release.confirm"
const ReleaseAck = "release.ack"

const releaseConfirmationAttempts = 3

// panelJournalIP asks the kernel which local address it would use for egress.
// Connecting a UDP socket selects a route without sending any packets.
func panelJournalIP() string {
	for _, destination := range []string{"192.0.2.1:9", "[2001:db8::1]:9"} {
		conn, err := net.Dial("udp", destination)
		if err == nil {
			ip := conn.LocalAddr().(*net.UDPAddr).IP.String()
			conn.Close()
			return ip
		}
	}
	return "127.0.0.1"
}

type ReleaseUpdate struct {
	CoLocated             bool         `json:"co_located,omitempty"`
	Ceiling               string       `json:"ceiling,omitempty"`
	PanelOperation        util.UUID    `json:"panel_operation,omitempty"`
	PanelVersion          string       `json:"panel_version,omitempty"`
	ExecutorVersion       int          `json:"executor_version,omitempty"`
	RetryID               util.UUID    `json:"retry_id,omitempty"`
	LaunchError           string       `json:"launch_error,omitempty"`
	ConfirmationStartedAt time.Time    `json:"confirmation_started_at,omitzero"`
	ConfirmAttempts       int          `json:"confirm_attempts,omitempty"`
	ConfirmError          string       `json:"confirm_error,omitempty"`
	OperationID           util.UUID    `json:"operation_id"`
	NodeID                util.UUID    `json:"node_id"`
	Plan                  updates.Plan `json:"plan"`
	StartedAt             time.Time    `json:"started_at"`
	Base                  string       `json:"base"`
}

func (p ReleaseUpdate) Message(kind string) queue.Message {
	raw, _ := json.Marshal(p)
	return queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: kind, Payload: raw, Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: p.StartedAt}
}

type ReleaseUpdateHandler struct {
	Operations OperationJournal
	Service    *updates.Service
	Journal    provisioning.ActionRecorder
}

func (h ReleaseUpdateHandler) Handle(ctx context.Context, m queue.Message) (result Result, err error) {
	var p ReleaseUpdate
	if e := json.Unmarshal(m.Payload, &p); e != nil || p.OperationID.IsZero() || p.Plan.ID != p.OperationID {
		return Result{Status: queue.StatusFailed, PublicReason: "Invalid release update state"}, nil
	}
	versions := map[string]any{}
	observed := func(c updates.Installed, version string) {
		if v, err := updates.Version(version); err == nil && c.Component.Valid() {
			versions["version."+string(c.Component)] = map[string]any{"installation_id": c.InstallationID, "version": v}
		}
	}
	defer func() {
		if len(versions) > 0 {
			result.ConfigurationEvidence = versions
		}
	}()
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
		if action == "observe" || action == "journal-ack" {
			return h.Service.ReadJournalPage(provisioning.ObservationContext(ctx), p.NodeID, p.OperationID, action, through...)
		}
		script, e := updates.ControlScript(p.OperationID, action, through...)
		if p.ExecutorVersion >= 2 {
			script, e = updates.AttemptControlScript(p.OperationID, p.RetryID, action)
		}
		if e != nil {
			return "", e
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
		return p.ConfirmAttempts >= releaseConfirmationAttempts || (!p.ConfirmationStartedAt.IsZero() && time.Since(p.ConfirmationStartedAt) >= 2*time.Hour)
	}
	switch m.Type {
	case ReleaseAdmission:
		if !p.PanelOperation.IsZero() {
			panel, err := h.Operations.GetOperation(ctx, p.PanelOperation)
			if err != nil {
				return Result{}, err
			}
			if panel.State == "running" || panel.State == "waiting" {
				return Result{Status: queue.StatusPending, RetryAt: time.Now().Add(5 * time.Second), PublicReason: "Waiting for the panel update"}, nil
			}
			if panel.State != "done" {
				reason := panel.State
				if len(panel.Steps) > 0 {
					step := panel.Steps[len(panel.Steps)-1]
					if step.Reason != "" {
						reason = step.Reason
					}
				}
				return Result{Status: queue.StatusFailed, PublicReason: fmt.Sprintf("Panel update %s did not complete: %s", p.PanelOperation, reason)}, nil
			}
			actual, err := h.Service.PanelVersion(ctx)
			if err != nil {
				return Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(err.Error())}, nil
			}
			if n, e := updates.Compare(p.PanelVersion, actual); e != nil || n != 0 {
				return Result{Status: queue.StatusFailed, PublicReason: "The expected panel version was not confirmed; review a new plan"}, nil
			}
		}
		fresh, err := h.Service.PrepareSingle(ctx, p.NodeID, p.Plan.Release.Version, p.Ceiling)
		if err != nil {
			return Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text("Could not revalidate the plan: " + err.Error() + ". Retry after a temporary failure; if the host changed, review a new plan")}, nil
		}
		if err := h.Service.ReviewFirewall(ctx, p.NodeID, &fresh, p.Plan.Firewall != nil); err != nil {
			return Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(err.Error())}, nil
		}
		if fresh.Firewall != nil && len(fresh.Firewall.Blockers) > 0 {
			return Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(fresh.Firewall.Blockers[0])}, nil
		}
		fresh.ID = p.Plan.ID
		if p.CoLocated {
			if p.PanelOperation.IsZero() || fresh.Inventory.HostID != p.Plan.Inventory.HostID || fresh.Inventory.VPSFingerprint.IsZero() || fresh.Inventory.VPSFingerprint != p.Plan.Inventory.VPSFingerprint {
				return Result{Status: queue.StatusFailed, PublicReason: "Co-located VPS inventory changed; review a new plan"}, nil
			}
			// The reviewed panel replacement necessarily changed the full host
			// fingerprint. Require the entire VPS subset and all planned actions to match.
			p.Plan.Inventory = fresh.Inventory
		}
		// An already queued release may predate path snapshots. Capture its
		// baseline before launch while still matching the reviewed inventory.
		if p.Plan.NetworkPaths == nil {
			p.Plan.NetworkPaths = fresh.NetworkPaths
		}
		if !reflect.DeepEqual(fresh, p.Plan) {
			return Result{Status: queue.StatusFailed, PublicReason: "Host state or release plan changed before launch; review a new plan"}, nil
		}
		if p.CoLocated {
			journal, ok := h.Operations.(interface {
				ReserveReleaseHost(context.Context, ReleaseUpdate) error
			})
			if !ok {
				return Result{}, fmt.Errorf("release reservations unavailable")
			}
			if err := journal.ReserveReleaseHost(ctx, p); err != nil {
				return Result{Status: queue.StatusFailed, PublicReason: diagnostics.Text(err.Error())}, nil
			}
		}
		var selection string
		switch fresh.Inventory.UFWMode {
		case firewall.UFWAbsent:
			selection = "UFW is not installed. This update requires no UFW rules."
		case firewall.UFWInactive:
			selection = "UFW is disabled. This update requires no UFW rules."
		case firewall.UFWActive:
			selection = "UFW is active."
		}
		if fresh.Firewall != nil && fresh.Inventory.UFWMode == firewall.UFWActive {
			selection = "UFW activation requested. UFW is already active."
		} else if fresh.Firewall != nil {
			selection = "UFW activation requested."
		}
		if selection != "" {
			now := time.Now().UnixMilli()
			action := provisioning.Action{ID: p.OperationID.Derive("release/ufw-selection"), Kind: "check", Name: selection, Step: ReleaseAdmission, Executor: "Panel", State: "done", StartedAtMS: now, FinishedAtMS: now}
			if err := h.Journal.RecordAction(ctx, m.ID, action); err != nil {
				return Result{}, err
			}
		}
		p.StartedAt = time.Now()
		if fresh.Firewall != nil && fresh.Inventory.UFWMode != firewall.UFWActive {
			return next(ReleaseFirewall, 0), nil
		}
		return next(ReleaseLaunch, 0), nil
	case ReleaseNotStarted:
		if p.LaunchError != "" {
			return fail(fmt.Errorf("No executor was launched: %s", p.LaunchError)), nil
		}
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
	case ReleaseFirewall:
		run := func(ctx context.Context, script string) (string, error) { return h.Service.Run(ctx, p.NodeID, script) }
		err := updates.ActivateHost(ctx, p.OperationID, p.Plan.Inventory.UFWMode, p.Plan.Firewall, run, func(ctx context.Context) error { return h.Service.VerifyCurrentHost(ctx, p.NodeID, p.Plan) })
		var restored *updates.FirewallRestoredError
		if err != nil && !errors.As(err, &restored) {
			return fail(err), nil
		}
		if restored != nil && h.Journal != nil {
			now := time.Now().UnixMilli()
			action := provisioning.Action{ID: p.OperationID.Derive("release/ufw-rollback"), Kind: "check", Name: "UFW changes rolled back", Step: ReleaseFirewall, Executor: "Panel", State: "done", Output: diagnostics.Text(restored.Error()), StartedAtMS: now, FinishedAtMS: now}
			if err := h.Journal.RecordAction(ctx, m.ID, action); err != nil {
				return Result{}, err
			}
		}
		inv, invErr := h.Service.InventoryAfterActivation(ctx, p.NodeID, p.OperationID, p.Plan.Inventory)
		if invErr != nil {
			return fail(invErr), nil
		}
		p.Plan.Inventory = inv
		result := next(ReleaseLaunch, 0)
		if restored != nil {
			result.PublicReason = restored.Error()
		} else {
			result.PublicReason = "UFW enabled and verified"
		}
		return result, nil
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
		if e != nil {
			p.LaunchError = diagnostics.Text(e.Error())
		}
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
			Components map[string]struct {
				Actual string `json:"actual_version"`
			} `json:"components"`
			CheckpointVersion int                       `json:"checkpoint_version"`
			Attempt           util.UUID                 `json:"attempt"`
			PreviousAttempts  []util.UUID               `json:"previous_attempts"`
			ObserverAttempt   *util.UUID                `json:"observer_attempt"`
			State             string                    `json:"state"`
			Error             string                    `json:"error"`
			Actions           []provisioning.Action     `json:"actions"`
			Journal           *provisioning.ActionBatch `json:"journal"`
		}
		if e = json.Unmarshal([]byte(raw), &state); e != nil {
			return fail(e), nil
		}
		for _, c := range p.Plan.Components {
			if record, ok := state.Components[string(c.Installed.Component)]; ok {
				if version, e := updates.Version(record.Actual); e == nil {
					observed(c.Installed, version)
				}
			}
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
		// The host commits this token before accepting attempt-scoped controls.
		// A transport error alone cannot tell whether resume reached that commit.
		if p.ExecutorVersion >= 2 && !p.RetryID.IsZero() {
			accepted := state.Attempt
			if state.ObserverAttempt != nil {
				accepted = *state.ObserverAttempt
			}
			if accepted != p.RetryID {
				if state.CheckpointVersion != 2 {
					return fail(fmt.Errorf("Host checkpoint does not support explicit release attempts")), nil
				}
				if state.Attempt == p.RetryID || slices.Contains(state.PreviousAttempts, p.RetryID) {
					return fail(fmt.Errorf("Release attempt was superseded on the host")), nil
				}
				r := next(ReleaseResume, 10*time.Second)
				r.PublicReason = "Host has not accepted this release attempt; retrying continuation"
				return r, nil
			}
		}
		if h.Journal == nil {
			return fail(fmt.Errorf("update action journal unavailable")), nil
		}
		// HostID remains in the immutable inventory; Host is the executor address.
		host := ""
		if p.NodeID.IsZero() {
			host = panelJournalIP()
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
			return Result{Status: queue.StatusPending, RetryAt: time.Now().Add(2 * time.Second), PublicReason: "Observing the existing host executor"}, nil
		case "awaiting_confirmation":
			firstCheck := p.ConfirmationStartedAt.IsZero()
			if firstCheck {
				p.ConfirmationStartedAt = time.Now()
			}
			if confirmationExpired() {
				return confirmationFailure(), nil
			}
			if e = h.Service.ReadyWithVersions(ctx, p.Plan, p.StartedAt, observed); e != nil {

				r := Result{Status: queue.StatusPending, RetryAt: time.Now().Add(5 * time.Second), PublicReason: e.Error()}
				action := provisioning.Action{ID: p.OperationID.Derive("release/readiness/" + p.RetryID.String()), Kind: "wait", Name: "Wait for expected agent versions and configuration confirmation", Step: ReleaseObserve, Executor: "Panel", State: "waiting", StartedAtMS: p.StartedAt.UnixMilli(), Output: diagnostics.Text(e.Error())}
				if err := h.Journal.RecordAction(ctx, m.ID, action); err != nil {
					return Result{}, err
				}
				if firstCheck {
					r = next(ReleaseObserve, 5*time.Second)
					r.PublicReason = e.Error()
				}
				return r, nil
			}
			action := provisioning.Action{ID: p.OperationID.Derive("release/readiness/" + p.RetryID.String()), Kind: "wait", Name: "Expected versions and configuration confirmed", Step: ReleaseObserve, Executor: "Panel", State: "done", StartedAtMS: p.StartedAt.UnixMilli(), FinishedAtMS: time.Now().UnixMilli()}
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
		if p.ConfirmationStartedAt.IsZero() {
			p.ConfirmationStartedAt = time.Now()
		}
		if confirmationExpired() {
			return next(ReleaseObserve, 0), nil
		}
		p.ConfirmAttempts++
		card := provisioning.Action{ID: m.ID.Derive("release-confirmation"), Kind: "release_confirmation", Name: "Finalize release", Step: fmt.Sprintf("%s.%d", ReleaseConfirm, p.ConfirmAttempts), Executor: "Panel", State: "running", StartedAtMS: time.Now().UnixMilli()}
		if h.Journal != nil {
			if err := h.Journal.RecordAction(ctx, m.ID, card); err != nil {
				return Result{}, err
			}
			ctx = provisioning.WithActionRecorder(ctx, h.Journal, m.ID, card.Step)
		}
		e := h.Service.ReadyWithVersions(ctx, p.Plan, p.StartedAt, observed)
		if e == nil && !p.NodeID.IsZero() && (p.Plan.Inventory.UFWMode != "" || p.Plan.Firewall != nil) {
			e = h.Service.VerifyUpdatedPaths(ctx, p.NodeID, p.Plan)
		}
		if e == nil {
			_, e = control("confirm")
		}
		card.FinishedAtMS = time.Now().UnixMilli()
		card.State = "done"
		if e != nil {
			p.ConfirmError = diagnostics.Text(e.Error())
			card.State, card.Output = "failed", p.ConfirmError
		}
		if h.Journal != nil {
			if err := h.Journal.RecordAction(ctx, m.ID, card); err != nil {
				return Result{}, err
			}
		}
		if e != nil {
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

// ReleaseOperation is admitted together with the other reviewed targets.
// Its first durable step waits for the panel and rechecks the approved plan.
type ReleaseOperation struct {
	Op     Operation
	Update ReleaseUpdate
}
