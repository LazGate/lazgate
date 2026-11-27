package operations_test

import (
	"encoding/json"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	agentamnezia "laz/internal/server/agent/amnezia"
	agenthysteria "laz/internal/server/agent/hysteria"
	agentoperations "laz/internal/server/agent/operations"
)

func testID(name string) util.UUID {
	return util.MustParse("4ee0eb58-13da-4360-992d-5292f595b0a7").Derive(name)
}

func TestMessageConstructorsUseTypedServerActor(t *testing.T) {
	op, node, initiator := testID("operation"), testID("node"), testID("initiator")
	for name, msg := range map[string]queue.Message{
		"auth":     agentoperations.NewAuthRefreshMessage(agentoperations.AuthRefreshPayload{NodeID: node, UserID: testID("user"), Initiator: initiator}),
		"restart":  (agentoperations.RestartPayload{ID: op, NodeID: node, Initiator: initiator}).Message(),
		"settings": (agentoperations.SettingsUpdate{OperationID: op, NodeID: node, Initiator: initiator}).Message(agentoperations.SettingsApply),
		"awg":      agentamnezia.NewAWGInstallMessage(op, agentamnezia.AWGState{EventPrincipal: initiator, Deadline: time.Now().Add(time.Hour)}),
		"hysteria": agenthysteria.NewHysteriaInstallMessage(op, agenthysteria.InstallState{EventPrincipal: initiator}),
		"remove":   agenthysteria.NewHysteriaUninstallMessage(op, agenthysteria.UninstallState{EventPrincipal: initiator}),
	} {
		t.Run(name, func(t *testing.T) {
			if err := msg.ValidateIdentity(); err != nil {
				t.Fatal(err)
			}
			if err := msg.ValidateExpiry(); err != nil {
				t.Fatal(err)
			}
			if msg.ActorID != queue.ServerActorID {
				t.Fatalf("wrong actor: %s", msg.ActorID)
			}
		})
	}
}

func TestSettingsStepUUIDsAreStableAndDistinct(t *testing.T) {
	p := agentoperations.SettingsUpdate{OperationID: testID("operation"), NodeID: testID("node"), Initiator: testID("initiator")}
	seen := map[util.UUID]bool{}
	for _, step := range []string{agentoperations.SettingsApply, agentoperations.SettingsPublish, agentoperations.SettingsRollback} {
		msg := p.Message(step)
		if msg.ID != p.Message(step).ID || msg.ID != p.OperationID.Derive(step) || seen[msg.ID] {
			t.Fatalf("unstable or repeated step UUID: %s", step)
		}
		seen[msg.ID] = true
		var decoded agentoperations.SettingsUpdate
		if err := json.Unmarshal(msg.Payload, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.OperationID != p.OperationID || decoded.NodeID != p.NodeID || decoded.Initiator != p.Initiator {
			t.Fatal("UUID payload roundtrip changed identity")
		}
	}
}
