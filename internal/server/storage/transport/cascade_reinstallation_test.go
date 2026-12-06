package transport

import (
	"context"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"testing"
	"time"
)

func TestCascadeReinstallationInvalidatesSourceAndSeedsEditableDraft(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	p := operations.CascadeUpdate{OperationID: util.New(), NodeID: util.New(), Initiator: util.New(), Name: "fixture", DeadlineMS: time.Now().Add(time.Hour).UnixMilli()}
	m := p.Message(operations.CascadePrepare)
	op := operations.Operation{ID: p.OperationID, NodeID: p.NodeID, Initiator: p.Initiator, Kind: "cascade.update"}
	if err := st.StartOperation(ctx, op, "node:"+p.NodeID.String(), m); err != nil {
		t.Fatal(err)
	}
	if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed}); err != nil {
		t.Fatal(err)
	}
	old, err := st.GetOperation(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	id := util.New()
	if err = st.StartCascadeReinstallation(ctx, op.ID, id, p.Initiator); err != nil {
		t.Fatal(err)
	}
	if err = st.StartCascadeReinstallation(ctx, op.ID, util.New(), p.Initiator); err == nil {
		t.Fatal("duplicate accepted")
	}
	if err = st.ContinueOperation(ctx, op.ID, p.Initiator, old.AttemptID); err == nil {
		t.Fatal("source continuation accepted")
	}
	draft, err := st.CascadeDraft(ctx, id)
	if err != nil || draft.OperationID != id || draft.Name != p.Name {
		t.Fatal(draft, err)
	}
}
