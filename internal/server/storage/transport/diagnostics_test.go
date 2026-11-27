package transport

import (
	"context"
	"strings"
	"testing"

	"laz/internal/common/diagnostics"
	"laz/internal/common/queue"
	operations "laz/internal/server/agent/operations"
	"laz/internal/server/common/events"
	"laz/internal/server/common/model"
)

func TestDiagnosticPersistenceAndEventDelivery(t *testing.T) {
	ctx := context.Background()
	transport, st := newTestStores(t)
	msg := enqueueAndLease(t, ctx, transport, "diagnostic-error")
	if err := st.Complete(ctx, msg, operations.Result{Status: queue.StatusFailed, Output: []byte("Authorization: canary"), Events: []model.Event{{Topic: events.AdminTopic(testID("admin")), Type: "operation.failed", Message: "password=canary", PayloadJSON: `{"step":"apply","nested":{"private_key":"canary"}}`}}}); err != nil {
		t.Fatal(err)
	}
	var saved string
	if err := st.db.QueryRow("select error from transport_outbox_messages where id=?", msg.ID).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	if saved != diagnostics.Redacted {
		t.Fatal("raw error persisted")
	}
	delivered, err := collectDeliveredEvents(st, events.AdminTopic(testID("admin")), 10)
	if err != nil || len(delivered) != 1 {
		t.Fatal("event missing", err)
	}
	if strings.Contains(delivered[0].PayloadJSON, "canary") || delivered[0].Message != diagnostics.Redacted || !strings.Contains(delivered[0].PayloadJSON, "apply") {
		t.Fatal("event leaked diagnostic or lost metadata")
	}
}
