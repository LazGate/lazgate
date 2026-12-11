package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/common/firewall"
	"laz/internal/common/queue"

	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/updates"
	"laz/internal/server/common/model"
	"strings"
	"testing"
	"time"
)

type updateRecorder struct{ actions []provisioning.Action }

func (r *updateRecorder) RecordAction(_ context.Context, _ util.UUID, a provisioning.Action) error {
	r.actions = append(r.actions, a)
	return nil
}
func TestAmbiguousLaunchOnlyObserves(t *testing.T) {
	id := util.New()
	p := ReleaseUpdate{OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id}, StartedAt: time.Now()}
	calls := 0
	h := ReleaseUpdateHandler{Service: &updates.Service{RunRemote: func(context.Context, util.UUID, string) (string, error) {
		calls++
		return "", errors.New("SSH disconnected")
	}}}
	result, e := h.Handle(context.Background(), p.Message(ReleaseLaunch))
	if e != nil || len(result.Next) != 1 || result.Next[0].Type != ReleaseObserve || calls != 1 {
		t.Fatalf("unsafe retry: %+v %v", result, e)
	}
	result, e = h.Handle(context.Background(), result.Next[0])
	if e != nil || len(result.Next) != 0 || result.Status != queue.StatusPending {
		t.Fatalf("observation triggered replay: %+v %v", result, e)
	}
}
func TestFailedHostImportsRealExitAndRetainsLock(t *testing.T) {
	id := util.New()
	p := ReleaseUpdate{OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id}, StartedAt: time.Now()}
	code := 17
	raw, _ := json.Marshal(map[string]any{"state": "failed", "error": "migration failed", "actions": []provisioning.Action{{ID: util.New(), Step: ReleaseObserve, ExitCode: &code, State: "failed", Output: "error"}}})
	recorder := &updateRecorder{}
	calls := 0
	h := ReleaseUpdateHandler{Journal: recorder, Service: &updates.Service{RunRemote: func(context.Context, util.UUID, string) (string, error) { calls++; return string(raw), nil }}}
	result, e := h.Handle(context.Background(), p.Message(ReleaseObserve))
	if e != nil || result.Status != queue.StatusFailed || !result.KeepOperationLock || len(result.Next) != 0 || len(recorder.actions) != 1 || *recorder.actions[0].ExitCode != 17 || calls != 2 {
		t.Fatalf("lost failure evidence: %+v %v %d", result, e, calls)
	}
}

func TestReleaseObservationCannotBeSkippedByMaintenancePolicy(t *testing.T) {
	// The guard must bypass its node policy before consulting a node or generating
	// an "applied" result. A nil Store makes accidental policy entry fail loudly.
	handler := &Lifecycle{}
	id := util.New()
	p := ReleaseUpdate{OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id}, StartedAt: time.Now()}
	for _, kind := range []string{ReleaseLaunch, ReleaseObserve, ReleaseConfirm, ReleaseAck} {
		result, e := handler.Guard(context.Background(), p.Message(kind))
		if e != nil || result != nil {
			t.Fatalf("release step was skipped: %s %+v %v", kind, result, e)
		}
	}
}

type batchRecorder struct {
	updateRecorder
	failure   error
	committed bool
	batch     provisioning.ActionBatch
}

func (r *batchRecorder) RecordActionBatch(_ context.Context, _, _ util.UUID, b provisioning.ActionBatch) error {
	if r.failure != nil {
		return r.failure
	}
	r.committed = true
	r.batch = b
	return nil
}
func TestJournalAcknowledgementRequiresDurableCommit(t *testing.T) {
	for _, failCommit := range []bool{false, true} {
		id := util.New()
		p := ReleaseUpdate{OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id}, StartedAt: time.Now()}
		batch := provisioning.ActionBatch{Through: 1, Events: []provisioning.ActionEvent{{Sequence: 1, Action: provisioning.Action{ID: util.New()}, Output: "full output"}}}
		raw, _ := json.Marshal(map[string]any{"state": "failed", "journal": batch})
		recorder := &batchRecorder{}
		if failCommit {
			recorder.failure = errors.New("disk full")
		}
		calls := 0
		h := ReleaseUpdateHandler{Journal: recorder, Service: &updates.Service{RunRemote: func(_ context.Context, _ util.UUID, script string) (string, error) {
			calls++
			if calls == 1 {
				return string(raw), nil
			}
			if !recorder.committed {
				t.Fatal("acknowledged before commit")
			}
			expected, _ := updates.ControlScript(id, "journal-ack", 1)
			if script != expected {
				t.Fatalf("unexpected control command: %s", script[len(script)-80:])
			}
			return "{}", nil
		}}}
		result, err := h.Handle(context.Background(), p.Message(ReleaseObserve))
		if failCommit {
			if err == nil || calls != 1 {
				t.Fatalf("failed import acknowledged: %v %d", err, calls)
			}
		} else if err != nil || calls != 2 || result.Status != queue.StatusPending {
			t.Fatalf("page did not advance to observation: %+v %v %d", result, err, calls)
		}
	}
}

func TestFinalizationFailureIsVisibleAndBounded(t *testing.T) {
	for _, expired := range []bool{false, true} {
		t.Run(fmt.Sprint(expired), func(t *testing.T) {
			id := util.New()
			p := ReleaseUpdate{OperationID: id, NodeID: util.New(), StartedAt: time.Now(), Plan: updates.Plan{ID: id, Components: []updates.PlannedComponent{{Installed: updates.Installed{Component: updates.LazGate}, Target: updates.ComponentRelease{Version: "1.0.0"}}}}}
			if expired {
				p.ConfirmationStartedAt = time.Now().Add(-3 * time.Hour)
			}
			confirms := 0
			hostState := "awaiting_confirmation"
			recorder := &updateRecorder{}
			h := ReleaseUpdateHandler{Journal: recorder, Service: &updates.Service{ServerVersion: "1.0.0", RunRemote: func(_ context.Context, _ util.UUID, script string) (string, error) {
				for _, action := range []string{"observe", "confirm", "fail-confirmation", "receipt"} {
					want, _ := updates.ControlScript(id, action)
					if script != want {
						continue
					}
					switch action {
					case "observe":
						return `{"state":"` + hostState + `"}`, nil
					case "confirm":
						confirms++
						return "", errors.New("old uninstaller checksum mismatch")
					case "fail-confirmation":
						hostState = "failed"
						return `{}`, nil
					default:
						return `{}`, nil
					}
				}
				t.Fatal("unexpected command")
				return "", nil
			}}}
			msg := p.Message(ReleaseConfirm)
			for i := 0; i < 10; i++ {
				r, e := h.Handle(context.Background(), msg)
				if e != nil {
					t.Fatal(e)
				}
				if r.Status == queue.StatusFailed {
					if !r.KeepOperationLock || r.PublicReason == "" {
						t.Fatal("missing terminal diagnostic", r)
					}
					if !expired && (confirms != 3 || !strings.Contains(r.PublicReason, "checksum mismatch") || len(recorder.actions) < 3) {
						t.Fatal("failure lost or wrong retry count", confirms, r)
					}
					if expired && confirms != 0 {
						t.Fatal("attempt after deadline")
					}
					return
				}
				if len(r.Next) != 1 {
					t.Fatal("missing next step", r)
				}
				msg = r.Next[0]
			}
			t.Fatal("unbounded finalization loop")
		})
	}
}

func TestLostFinalConfirmationResponseObservesSuccessBeforeGivingUp(t *testing.T) {
	id := util.New()
	p := ReleaseUpdate{OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id}, StartedAt: time.Now().Add(-3 * time.Hour), ConfirmAttempts: 3, ConfirmError: "connection lost"}
	h := ReleaseUpdateHandler{Journal: &updateRecorder{}, Service: &updates.Service{RunRemote: func(_ context.Context, _ util.UUID, script string) (string, error) {
		want, _ := updates.ControlScript(id, "observe")
		if script != want {
			t.Fatal("unexpected destructive confirmation failure")
		}
		return `{"state":"success"}`, nil
	}}}
	result, err := h.Handle(context.Background(), p.Message(ReleaseObserve))
	if err != nil || len(result.Next) != 1 || result.Next[0].Type != ReleaseAck {
		t.Fatal("successful confirmation treated as failure", result, err)
	}
}

func TestFinalizationDeliverySurvivesDisconnect(t *testing.T) {
	for _, broken := range []string{"observe", "fail-confirmation", "receipt", "ack"} {
		t.Run(broken, func(t *testing.T) {
			id := util.New()
			p := ReleaseUpdate{OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id}, StartedAt: time.Now().Add(-3 * time.Hour), ConfirmAttempts: 3, ConfirmError: "original checksum failure"}
			state := "awaiting_confirmation"
			if broken == "ack" {
				state = "success"
			}
			disconnected := true
			received := false
			h := ReleaseUpdateHandler{Journal: &updateRecorder{}, Service: &updates.Service{RunRemote: func(_ context.Context, _ util.UUID, script string) (string, error) {
				for _, action := range []string{"observe", "fail-confirmation", "receipt", "ack", "confirm"} {
					expected, _ := updates.ControlScript(id, action)
					if script != expected {
						continue
					}
					if action == "confirm" {
						t.Fatal("exhausted confirmation was replayed")
					}
					if action == broken && disconnected {
						disconnected = false
						return "", errors.New("SSH disconnected")
					}
					switch action {
					case "observe":
						return `{"state":"` + state + `"}`, nil
					case "fail-confirmation":
						state = "failed"
					case "receipt", "ack":
						received = true
					}
					return `{}`, nil
				}
				t.Fatal("unknown command")
				return "", nil
			}}}
			msg := p.Message(ReleaseObserve)
			waited := false
			for i := 0; i < 10; i++ {
				r, e := h.Handle(context.Background(), msg)
				if e != nil {
					t.Fatal(e)
				}
				if !r.RetryAt.IsZero() {
					waited = true
					if r.Status != queue.StatusPending || r.PublicReason == "" {
						t.Fatal("missing delivery wait", r)
					}
					continue
				}
				if len(r.Next) > 0 {
					msg = r.Next[0]
					continue
				}
				if !waited || !received {
					t.Fatal("finished before result delivery", r)
				}
				if broken == "ack" {
					if r.Status != queue.StatusApplied {
						t.Fatal(r)
					}
				} else if r.Status != queue.StatusFailed || !strings.Contains(r.PublicReason, p.ConfirmError) {
					t.Fatal("lost final failure", r)
				}
				return
			}
			t.Fatal("did not settle after connectivity returned")
		})
	}
}

type journalHostStore struct{ updates.Store }

func (journalHostStore) GetActiveNodeInstance(util.UUID) (model.NodeInstance, error) {
	return model.NodeInstance{Host: "192.0.2.10"}, nil
}
func TestBatchJournalUsesVPSAddress(t *testing.T) {
	id := util.New()
	p := ReleaseUpdate{OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id}, StartedAt: time.Now()}
	p.Plan.Inventory.HostID = util.New()
	recorder := &batchRecorder{}
	batch := provisioning.ActionBatch{Through: 1, Events: []provisioning.ActionEvent{{Sequence: 1, Action: provisioning.Action{ID: util.New()}}}}
	raw, _ := json.Marshal(map[string]any{"state": "running", "journal": batch})
	h := ReleaseUpdateHandler{Journal: recorder, Service: &updates.Service{Store: journalHostStore{}, RunRemote: func(context.Context, util.UUID, string) (string, error) { return string(raw), nil }}}
	if _, err := h.Handle(context.Background(), p.Message(ReleaseObserve)); err != nil {
		t.Fatal(err)
	}
	if recorder.batch.Events[0].Action.Host != "192.0.2.10" {
		t.Fatal("UUID used as executor address", recorder.batch)
	}
}

func TestFailureDeliveryReobservesConcurrentConfirmationSuccess(t *testing.T) {
	id := util.New()
	p := ReleaseUpdate{OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id}, StartedAt: time.Now(), ConfirmAttempts: 3}
	state := "awaiting_confirmation"
	h := ReleaseUpdateHandler{Journal: &updateRecorder{}, Service: &updates.Service{RunRemote: func(_ context.Context, _ util.UUID, script string) (string, error) {
		for _, action := range []string{"observe", "fail-confirmation", "ack"} {
			want, _ := updates.ControlScript(id, action)
			if script != want {
				continue
			}
			switch action {
			case "observe":
				return `{"state":"` + state + `"}`, nil
			case "fail-confirmation":
				state = "success"
			}
			return `{}`, nil
		}
		t.Fatal("unexpected finalization replay or failed receipt")
		return "", nil
	}}}
	msg := p.Message(ReleaseObserve)
	for i := 0; i < 4; i++ {
		result, err := h.Handle(context.Background(), msg)
		if err != nil {
			t.Fatal(err)
		}
		if result.Status == queue.StatusFailed {
			t.Fatal("concurrent success lost", result)
		}
		if len(result.Next) == 0 {
			if msg.Type != ReleaseAck {
				t.Fatal("premature completion", result)
			}
			return
		}
		msg = result.Next[0]
	}
	t.Fatal("successful executor was not acknowledged")
}

func TestConfirmedMissingReleaseStopsAndRequiresExplicitLaunchRetry(t *testing.T) {
	id := util.New()
	p := ReleaseUpdate{ExecutorVersion: 2, OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id}, StartedAt: time.Now()}
	h := ReleaseUpdateHandler{Service: &updates.Service{RunRemote: func(context.Context, util.UUID, string) (string, error) { return `{"state":"not_started"}`, nil }}}
	observeRemote := h.Service.RunRemote
	h.Service.RunRemote = func(context.Context, util.UUID, string) (string, error) { return "", errors.New("SSH launch rejected") }
	launch, err := h.Handle(t.Context(), p.Message(ReleaseLaunch))
	if err != nil || len(launch.Next) != 1 {
		t.Fatal(launch, err)
	}
	h.Service.RunRemote = observeRemote
	result, err := h.Handle(t.Context(), launch.Next[0])
	if err != nil || len(result.Next) != 1 || result.Next[0].Type != ReleaseNotStarted {
		t.Fatal(result, err)
	}
	checkpoint := result.Next[0]
	result, err = h.Handle(context.Background(), checkpoint)
	if err != nil || result.Status != queue.StatusFailed || !result.KeepOperationLock || !result.RetryAt.IsZero() {
		t.Fatal(result, err)
	}
	if !strings.Contains(result.PublicReason, "SSH launch rejected") {
		t.Fatal(result)
	}
	next, err := PrepareContinuation("release.vps", checkpoint, util.New(), time.Now())
	if err != nil || next.Type != ReleaseAdmission {
		t.Fatal(next, err)
	}
	var replay ReleaseUpdate
	if err = json.Unmarshal(next.Payload, &replay); err != nil || !replay.RetryID.IsZero() || replay.LaunchError != "" {
		t.Fatal(replay, err)
	}

}

type panelJournal struct {
	OperationJournal
	state string
}

func (j panelJournal) GetOperation(context.Context, util.UUID) (Operation, error) {
	return Operation{State: j.state}, nil
}
func TestReleaseAdmissionWaitsForConfirmedPanel(t *testing.T) {
	id := util.New()
	p := ReleaseUpdate{OperationID: id, Plan: updates.Plan{ID: id}, PanelOperation: util.New(), PanelVersion: "1.5.0"}
	for _, state := range []string{"running", "waiting", "failed", "done"} {
		h := ReleaseUpdateHandler{Operations: panelJournal{state: state}, Service: &updates.Service{ServerVersion: "1.4.0"}}
		result, err := h.Handle(t.Context(), p.Message(ReleaseAdmission))
		want := queue.StatusFailed
		if state == "running" || state == "waiting" {
			want = queue.StatusPending
		}
		if err != nil || result.Status != want || len(result.Next) != 0 {
			t.Fatal(state, result, err)
		}
	}
}

func TestAdmissionContinuationRechecksReviewedPlanWithoutResumingExecutor(t *testing.T) {
	id := util.New()
	p := ReleaseUpdate{ExecutorVersion: 2, OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id, Release: updates.Release{Version: "v1.2.3"}}}
	next, err := PrepareContinuation("release.vps", p.Message(ReleaseAdmission), util.New(), time.Now())
	if err != nil || next.Type != ReleaseAdmission {
		t.Fatal(next, err)
	}
	var retried ReleaseUpdate
	if err = json.Unmarshal(next.Payload, &retried); err != nil || !retried.RetryID.IsZero() || retried.Plan.ID != id || retried.Plan.Release.Version != "v1.2.3" {
		t.Fatal(retried, err)
	}
}

func TestReleaseReadyAfterLongJournalImport(t *testing.T) {
	id := util.New()
	p := ReleaseUpdate{OperationID: id, NodeID: util.New(), StartedAt: time.Now().Add(-3 * time.Hour), Plan: updates.Plan{ID: id, Components: []updates.PlannedComponent{{Installed: updates.Installed{Component: updates.LazGate}, Target: updates.ComponentRelease{Version: "1.0.0"}}}}}
	h := ReleaseUpdateHandler{Journal: &updateRecorder{}, Service: &updates.Service{ServerVersion: "1.0.0", RunRemote: func(context.Context, util.UUID, string) (string, error) {
		return `{"state":"awaiting_confirmation"}`, nil
	}}}
	r, err := h.Handle(t.Context(), p.Message(ReleaseObserve))
	if err != nil || len(r.Next) != 1 || r.Next[0].Type != ReleaseConfirm {
		t.Fatal(r, err)
	}
}

func TestResumeReconcilesHostAttemptBeforeReceipt(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		rejectFirst, observerOnly bool
	}{
		{"systemd recovers", true, false}, {"lost reply after acceptance", false, false}, {"lost reply after observer handoff", false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			id, retry, old := util.New(), util.New(), util.New()
			p := ReleaseUpdate{ExecutorVersion: 2, OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id}, RetryID: retry, StartedAt: time.Now()}
			resume, _ := updates.ResumeScript(id, retry)
			observe, _ := updates.ControlScript(id, "observe")
			receipt, _ := updates.AttemptControlScript(id, retry, "receipt")
			accepted := false
			resumes, receipts := 0, 0
			h := ReleaseUpdateHandler{Journal: &updateRecorder{}, Service: &updates.Service{RunRemote: func(_ context.Context, _ util.UUID, script string) (string, error) {
				switch script {
				case resume:
					resumes++
					if tc.rejectFirst && resumes == 1 {
						return "", errors.New("systemd unavailable")
					}
					if accepted {
						t.Fatal("already accepted continuation was sent again")
					}
					accepted = true
					return "", errors.New("lost SSH reply")
				case observe:
					state := map[string]any{"checkpoint_version": 2, "state": "failed", "error": "host failure", "attempt": old}
					if accepted {
						if tc.observerOnly {
							state["observer_attempt"] = retry
						} else {
							state["attempt"] = retry
						}
					}
					raw, err := json.Marshal(state)
					return string(raw), err
				case receipt:
					if !accepted {
						t.Fatal("receipt sent before host acceptance")
					}
					receipts++
					return "{}", nil
				default:
					t.Fatal("unexpected control script")
				}
				return "", nil
			}}}
			msg := p.Message(ReleaseResume)
			for range 4 {
				r, err := h.Handle(t.Context(), msg)
				if err != nil {
					t.Fatal(err)
				}
				if r.Status == queue.StatusFailed && len(r.Next) == 0 && receipts == 1 && strings.Contains(r.PublicReason, "host failure") {
					return
				}
				if len(r.Next) != 1 {
					t.Fatal(r)
				}
				msg = r.Next[0]
			}
			t.Fatal("attempt did not finish")
		})
	}
}

func TestExplicitAckContinuationUsesConfirmedHostAttempt(t *testing.T) {
	for _, hostAttempt := range []util.UUID{{}, util.New()} {
		id := util.New()
		p := ReleaseUpdate{ExecutorVersion: 2, OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id}, RetryID: hostAttempt, StartedAt: time.Now()}
		msg, err := PrepareContinuation("release.vps", p.Message(ReleaseAck), util.New(), time.Now())
		if err != nil || msg.Type != ReleaseAck {
			t.Fatal(msg, err)
		}
		ack, _ := updates.AttemptControlScript(id, hostAttempt, "ack")
		called := false
		h := ReleaseUpdateHandler{Service: &updates.Service{RunRemote: func(_ context.Context, _ util.UUID, script string) (string, error) {
			if script != ack {
				t.Fatal("ack was sent with a different token")
			}
			called = true
			return "{}", nil
		}}}
		r, err := h.Handle(t.Context(), msg)
		if err != nil || r.Status != queue.StatusApplied || len(r.Next) != 0 || r.KeepOperationLock || !called {
			t.Fatal(r, err)
		}
	}
}

type readyFirewallNode struct {
	updates.Store
	installation util.UUID
}

func (s readyFirewallNode) GetNodeRuntime(util.UUID) (model.NodeRuntime, error) {
	return model.NodeRuntime{AgentStatus: "online", AgentVersion: "1.0.0", LastHeartbeatAt: time.Now()}, nil
}
func (s readyFirewallNode) GetActiveNodeInstance(id util.UUID) (model.NodeInstance, error) {
	return model.NodeInstance{ID: id.Derive("instance"), NodeID: id, Host: "127.0.0.1"}, nil
}
func (s readyFirewallNode) GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error) {
	return model.AgentInstallation{ID: s.installation}, nil
}
func TestReleaseConfirmRejectsUnverifiedNewUDPWithRecordedAction(t *testing.T) {
	id, node, installation := util.New(), util.New(), util.New()
	rec := new(updateRecorder)
	p := ReleaseUpdate{OperationID: id, NodeID: node, StartedAt: time.Now().Add(-time.Second), Plan: updates.Plan{ID: id, NodeIDs: []util.UUID{node}, Inventory: updates.Inventory{UFWMode: firewall.UFWActive}, NetworkPaths: []firewall.PlanEntry{{Requirement: firewall.Requirement{Component: "hysteria", Flow: firewall.Flow{Family: firewall.IPv4, Direction: firewall.Incoming, Transport: firewall.UDP, Port: 443}}}}, Components: []updates.PlannedComponent{{Installed: updates.Installed{Component: updates.Hysteria, InstallationID: installation}, Target: updates.ComponentRelease{Version: "1.0.0"}}}}}
	service := &updates.Service{Store: readyFirewallNode{installation: installation}, ConfirmHysteria: func(context.Context, util.UUID, util.UUID) error { return nil }}
	confirm, _ := updates.ControlScript(id, "confirm")
	service.RunRemote = func(ctx context.Context, node util.UUID, script string) (string, error) {
		switch {
		case script == confirm:
			t.Fatal("release confirmation sent despite blocked new UDP port")
		case script == firewall.InspectPublicIPv6:
			return "GLOBAL6: no", nil
		case strings.Contains(script, "LAZGATE_TRAFFIC"):
			return "UNVERIFIED IPv4 UDP/7443", nil
		}
		return "listen: ':7443'", nil
	}
	msg := p.Message(ReleaseConfirm)
	ctx := provisioning.WithActionRecorder(t.Context(), rec, msg.ID, ReleaseConfirm)
	result, err := (ReleaseUpdateHandler{Journal: rec, Service: service}).Handle(ctx, msg)
	if err != nil || len(result.Next) != 1 || result.Next[0].Type != ReleaseObserve || !strings.Contains(result.PublicReason, "7443") {
		t.Fatalf("missing release failure: %+v %v", result, err)
	}
	for _, a := range rec.actions {
		if a.Name == "Verify changed VPN ports and transit" && a.State == "failed" {
			return
		}
	}
	t.Fatal("blocked UDP check not recorded")
}

func TestPartialReleaseReportsObservedVersions(t *testing.T) {
	id := util.New()
	p := ReleaseUpdate{OperationID: id, NodeID: util.New(), Plan: updates.Plan{ID: id, Components: []updates.PlannedComponent{
		{Installed: updates.Installed{Component: updates.Hysteria, InstallationID: util.New()}, Target: updates.ComponentRelease{Version: "v2.0.0"}},
		{Installed: updates.Installed{Component: updates.Cascade, InstallationID: util.New()}, Target: updates.ComponentRelease{Version: "v2.0.0"}},
	}}}
	h := ReleaseUpdateHandler{Journal: &updateRecorder{}, Service: &updates.Service{RunRemote: func(context.Context, util.UUID, string) (string, error) {
		return `{"state":"running","components":{"hysteria-agent":{"actual_version":"v2.0.0"},"cascade":{"actual_version":"v1.0.0"}}}`, nil
	}}}
	r, err := h.Handle(t.Context(), p.Message(ReleaseObserve))
	if err != nil || r.RetryAt.IsZero() {
		t.Fatal(r, err)
	}
	for component, want := range map[string]string{"hysteria-agent": "v2.0.0", "cascade": "v1.0.0"} {
		got, ok := r.ConfigurationEvidence["version."+component].(map[string]any)
		if !ok || got["version"] != want {
			t.Fatal("unobserved version", r.ConfigurationEvidence)
		}
	}
}
