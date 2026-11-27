package amnezia

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	agentoperations "laz/internal/server/agent/operations"
	"laz/internal/server/common/events"
)

type awgStepExecutor func(context.Context, string, AWGState) (AWGStepResult, error)

func TestAWGInstallationOnlyFinishesSettingsAfterAcknowledgement(t *testing.T) {
	state := AWGState{Deadline: time.Now().Add(time.Hour)}
	msg := awgMessage(testUUID("install"), state, AWGApplySettingsStep, 0)
	var offline = true
	handler := AWGInstallHandler{ApplySettings: func(_ context.Context, requestID util.UUID, _ AWGState) (string, error) {
		if requestID != msg.ID {
			t.Fatalf("request changed: %s", requestID)
		}
		if offline {
			return "", errors.New("offline")
		}
		return "", nil
	}}
	if result, err := handler.Handle(context.Background(), msg); err == nil || len(result.Next) != 0 {
		t.Fatalf("offline: %+v %v", result, err)
	}
	offline = false
	if result, err := handler.Handle(context.Background(), msg); err != nil || len(result.Next) != 1 || result.Next[0].Type != "awg.install.done" {
		t.Fatalf("applied: %+v %v", result, err)
	}
}

func (f awgStepExecutor) ExecuteAWGStep(ctx context.Context, step string, state AWGState) (AWGStepResult, error) {
	return f(ctx, step, state)
}

func TestAWGInstallationUsesNormalOutboxContinuation(t *testing.T) {
	s := AWGState{EventPrincipal: testUUID("owner-id"), Deadline: time.Now().Add(time.Hour)}
	message := NewAWGInstallMessage(testUUID("installation"), s)
	if message.Type != "awg.install.prepare" {
		t.Fatal("queue must start after synchronous SSH bootstrap")
	}
	if strings.Contains(string(message.Payload), "bootstrap_password") || strings.Contains(string(message.Payload), "bootstrap_user") {
		t.Fatal("outbox schema contains bootstrap credentials")
	}
	handler := AWGInstallHandler{Installer: awgStepExecutor(func(_ context.Context, step string, state AWGState) (AWGStepResult, error) {
		state.BootID = "boot-one"
		return AWGStepResult{State: state, Next: "awg.install.launch", Wait: time.Second}, nil
	})}
	result, err := handler.Handle(context.Background(), message)
	if err != nil || result.Status != queue.StatusApplied || len(result.Next) != 1 || len(result.Events) != 1 {
		t.Fatalf("%+v %v", result, err)
	}
	if result.Events[0].Topic != events.AdminTopic(testUUID("owner-id")) {
		t.Fatal("event escaped its initiating admin")
	}
	if strings.Contains(result.Events[0].PayloadJSON, "sensitive") {
		t.Fatal("event leaked a secret")
	}
	var next AWGInstallPayload
	if err := json.Unmarshal(result.Next[0].Payload, &next); err != nil {
		t.Fatal(err)
	}
	if next.State.BootID != "boot-one" || next.OperationID != testUUID("installation") {
		t.Fatal("continuation lost state or retained bootstrap password")
	}
	if result.Next[0].Type != "awg.install.launch" || !result.Next[0].AvailableAt.After(time.Now()) {
		t.Fatal("continuation was not scheduled")
	}
}

func TestAWGFailureEventDoesNotExposeRemoteError(t *testing.T) {
	handler := AWGInstallHandler{Installer: awgStepExecutor(func(_ context.Context, _ string, state AWGState) (AWGStepResult, error) {
		return AWGStepResult{State: state}, &InstallError{Code: "INSTALLER_FAILED", detail: "private-key=secret"}
	})}
	result, err := handler.Handle(context.Background(), NewAWGInstallMessage(testUUID("installation"), AWGState{Deadline: time.Now().Add(time.Hour)}))
	if err != nil || result.Status != queue.StatusFailed || len(result.Events) != 1 {
		t.Fatalf("%+v %v", result, err)
	}
	if strings.Contains(string(result.Output)+result.Events[0].PayloadJSON, "private-key") {
		t.Fatal("remote error leaked")
	}
	var payload map[string]any
	if err := json.Unmarshal(result.Output, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["error_code"] != "INSTALLER_FAILED" || payload["error_id"] == "" {
		t.Fatal("missing safe diagnostic reference")
	}
}

func TestAWGShutdownDoesNotBecomeTerminalFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	handler := AWGInstallHandler{Installer: awgStepExecutor(func(_ context.Context, _ string, state AWGState) (AWGStepResult, error) {
		cancel()
		return AWGStepResult{State: state}, context.Canceled
	})}
	result, err := handler.Handle(ctx, NewAWGInstallMessage(testUUID("installation"), AWGState{Deadline: time.Now().Add(time.Hour)}))
	if !errors.Is(err, context.Canceled) || result.RetryAt.IsZero() || len(result.Events) != 0 {
		t.Fatalf("shutdown must leave a retryable step, not a failure event: %+v %v", result, err)
	}
}

func TestAWGStepsShareExpirationBase(t *testing.T) {
	base := time.Now().UTC().Truncate(time.Millisecond)
	state := AWGState{Deadline: base.Add(agentoperations.AWGOperationLifetime)}
	policy := agentoperations.ExpirationPolicy()
	for _, step := range AWGSteps {
		msg := awgMessage(testUUID("shared-base"), state, step, 10*time.Minute)
		if !msg.ExpirationBase.Equal(base) || !policy.Deadline(msg).Equal(state.Deadline.Add(5*time.Minute)) {
			t.Fatalf("step %s moved operation deadline: %+v", step, msg)
		}
	}
}
