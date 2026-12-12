package hysteria

import (
	"context"
	"encoding/json"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/ddns"
)

type sequenceInstaller struct{}

func (sequenceInstaller) ExecuteHysteriaStep(_ context.Context, step string, state InstallState) (StepResult, error) {
	return StepResult{State: state, Step: Step{Type: step, Status: StepOK}, Done: step == StepTypeDone}, nil
}
func TestInstallQueuePreservesOrderAndState(t *testing.T) {
	want := []string{StepTypeConnect, StepTypeCheckSystem, StepTypeCreateUser, StepTypeAddresses, StepTypeDNS, StepTypeInstallDetect, StepTypeDNSWait, StepTypeUFWCertificate, StepTypeCertificate, StepTypeUFWRules, StepTypeWriteConfig, StepTypeRegisterNode, StepTypeInstallAgent, StepTypeStartService, StepTypeVerify, StepTypeWaitAgent, StepTypeDone}
	initial := InitialSteps()
	if len(initial) != len(want) {
		t.Fatal(initial)
	}
	for i, step := range initial {
		if step.Type != want[i] || step.Status != StepPending {
			t.Fatal(initial)
		}
	}
	state := InstallState{NodeID: util.New(), InstallationID: util.New(), Input: InstallInput{DDNS: &ddns.Installation{EntryID: util.New(), Subdomain: "silver-comet", IPMode: "v4", IPv4: "auto"}}}
	operationID := util.New()
	msg := NewHysteriaInstallMessage(operationID, state)
	handler := HysteriaInstallHandler{Installer: sequenceInstaller{}}
	// Bootstrap has completed synchronously; the queue starts with installation.
	for _, step := range want[3:] {
		if msg.Type != step {
			t.Fatalf("got %s want %s", msg.Type, step)
		}
		var payload HysteriaInstallPayload
		if err := json.Unmarshal(msg.Payload, &payload); err != nil {
			t.Fatal(err)
		}
		if payload.OperationID != operationID || payload.State.NodeID != state.NodeID || payload.State.InstallationID != state.InstallationID {
			t.Fatal("continuation lost identity")
		}
		result, err := handler.Handle(context.Background(), msg)
		if err != nil {
			t.Fatal(err)
		}
		if step == StepTypeDone {
			if len(result.Next) != 0 {
				t.Fatal("continued after completion")
			}
			break
		}
		if len(result.Next) != 1 {
			t.Fatal(result)
		}
		msg = result.Next[0]
	}
}
