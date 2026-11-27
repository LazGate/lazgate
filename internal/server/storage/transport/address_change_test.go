package transport

import (
	"context"
	"errors"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/storageerrors"
	"path/filepath"
	"testing"
)

func TestAddressPreflightFailureUnlocksAndKeepsRetryDraft(t *testing.T) {
	ctx := context.Background()
	raw, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	p := operations.SettingsUpdate{OperationID: util.New(), NodeID: util.New(), Initiator: util.New(), AddressChange: &operations.AddressChange{Endpoint: "8.8.8.8", IPMode: "v4", IPv4: "auto"}}
	msg := p.Message(operations.SettingsNetwork)
	if err = st.StartOperation(ctx, operations.Operation{ID: p.OperationID, NodeID: p.NodeID, Initiator: p.Initiator, Kind: "amneziawg.addresses.update"}, "node:"+p.NodeID.String(), msg); err != nil {
		t.Fatal(err)
	}
	if err = st.Complete(ctx, msg, operations.Result{Status: queue.StatusFailed, PublicReason: "network unavailable"}); err != nil {
		t.Fatal(err)
	}
	if _, err = st.ActiveOperation(ctx, p.NodeID); !errors.Is(err, storageerrors.ErrNotFound) {
		t.Fatal("node still locked", err)
	}
	draft, err := st.OperationDraft(ctx, p.OperationID)
	if err != nil || draft.AddressChange == nil || draft.AddressChange.IPv4 != "auto" {
		t.Fatal("retry input lost", draft, err)
	}
	op, err := st.GetOperation(ctx, p.OperationID)
	if err != nil || op.State != "failed" || len(op.Steps) != 1 || op.Steps[0].Reason != "network unavailable" {
		t.Fatal(op, err)
	}
}
