package operations

import (
	"encoding/json"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
)

func TestFirewallTransitContinuation(t *testing.T) {
	payload := firewallTransitPayload{OperationID: util.New(), NodeID: util.New()}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	msg := queue.Message{ID: util.New(), Type: FirewallTransitReconcile, Status: queue.StatusFailed, Payload: raw}
	now, attempt := time.Now(), util.New()
	retry, err := PrepareContinuation(FirewallTransitReconcile, msg, attempt, now)
	if err != nil {
		t.Fatal(err)
	}
	var checkpoint struct {
		firewallTransitPayload
		Attempt util.UUID `json:"retry_id"`
	}
	if err := json.Unmarshal(retry.Payload, &checkpoint); err != nil {
		t.Fatal(err)
	}
	if retry.Type != msg.Type || retry.ID == msg.ID || retry.Status != queue.StatusPending ||
		!retry.AvailableAt.Equal(now) || checkpoint.firewallTransitPayload != payload || checkpoint.Attempt != attempt {
		t.Fatalf("bad reconciliation continuation: %+v, %+v", retry, checkpoint)
	}
	if ContinuationReason(FirewallTransitReconcile, SettingsApply) == "" {
		t.Fatal("unrelated checkpoints must not be replayed")
	}
}
