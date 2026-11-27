package transport

import (
	"context"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"testing"
	"time"
)

func TestMaintenanceCancelsPendingAndLateCompletion(t *testing.T) {
	q, st := newTestStores(t)
	ctx := context.Background()
	node, other := util.New(), util.New()
	id := util.New()
	p := operations.SettingsUpdate{OperationID: id, NodeID: node}
	m := p.Message(operations.SettingsApply)
	m.Type = operations.RestartVPN
	if err := st.StartOperation(ctx, operations.Operation{ID: id, NodeID: node, Initiator: util.New()}, "node:"+node.String(), m); err != nil {
		t.Fatal(err)
	}
	refresh := operations.NewAuthRefreshMessage(operations.AuthRefreshPayload{NodeID: node, UserID: util.New()})
	keep := operations.NewAuthRefreshMessage(operations.AuthRefreshPayload{NodeID: other, UserID: util.New()})
	for _, v := range []queue.Message{refresh, keep} {
		if err := q.Enqueue(ctx, v); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.CancelNodeCommands(ctx, node); err != nil {
		t.Fatal(err)
	}
	if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusApplied, Next: []queue.Message{p.Message(operations.SettingsPublish)}}); err != nil {
		t.Fatal(err)
	}
	items, err := q.LeasePending(ctx, queue.ServerActorID, 20, time.Minute, operations.ExpirationPolicy())
	if err != nil || len(items) != 1 || items[0].ID != keep.ID {
		t.Fatal(items, err)
	}
	op, err := st.GetOperation(ctx, id)
	if err != nil || op.State != "done" || len(op.Steps) != 1 || op.Steps[0].Reason == "" {
		t.Fatal(op, err)
	}
}
