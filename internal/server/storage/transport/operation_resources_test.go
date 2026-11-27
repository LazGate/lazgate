package transport

import (
	"context"
	"errors"
	"sync"
	"testing"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
)

func TestExpandOperationReservationsAtomic(t *testing.T) {
	_, st := newTestStores(t)
	ctx := context.Background()
	a := util.New()
	b := util.MustParse("ffffffff-ffff-4fff-8fff-ffffffffffff")
	free := util.MustParse("00000000-0000-4000-8000-000000000001")
	start := func(node util.UUID) operations.Operation {
		op := operations.Operation{ID: util.New(), NodeID: node, Initiator: util.New(), Kind: "cascade.update"}
		msg := operations.SettingsUpdate{OperationID: op.ID, NodeID: node}.Message(operations.SettingsApply)
		msg.Type = operations.RestartVPN
		if err := st.StartOperation(ctx, op, "node:"+node.String(), msg); err != nil {
			t.Fatal(err)
		}
		return op
	}
	first, other := start(a), start(b)
	if err := st.ReserveOperationNodes(ctx, first.ID, []util.UUID{free, b}); !errors.Is(err, operations.ErrOperationBusy) {
		t.Fatal(err)
	}
	if _, err := st.ActiveOperation(ctx, free); err == nil {
		t.Fatal("failed expansion partially reserved nodes")
	}
	if err := st.ReserveOperationNodes(ctx, first.ID, []util.UUID{a, free, free}); err != nil {
		t.Fatal(err)
	}
	if got, err := st.ActiveOperation(ctx, free); err != nil || got.ID != first.ID {
		t.Fatal(got, err)
	}
	if got, err := st.ActiveOperation(ctx, b); err != nil || got.ID != other.ID {
		t.Fatal(got, err)
	}
	if err := st.ReserveOperationNodes(ctx, util.New(), []util.UUID{util.New()}); !errors.Is(err, operations.ErrOperationBusy) {
		t.Fatal("missing operation expanded", err)
	}
	if _, err := st.db.Exec(`update server_operations set lock_key=null where id=?`, first.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.ReserveOperationNodes(ctx, first.ID, []util.UUID{a}); !errors.Is(err, operations.ErrOperationBusy) {
		t.Fatal("finished operation expanded", err)
	}
}

func TestConcurrentHostDiscoveryReservation(t *testing.T) {
	_, st := newTestStores(t)
	ctx := context.Background()
	nodes := []util.UUID{util.New(), util.New()}
	ops := []util.UUID{util.New(), util.New()}
	for i, id := range ops {
		op := operations.Operation{ID: id, NodeID: nodes[i], Initiator: util.New(), Kind: "cascade.update"}
		msg := operations.SettingsUpdate{OperationID: id, NodeID: nodes[i]}.Message(operations.SettingsApply)
		msg.Type = operations.RestartVPN
		if err := st.StartOperation(ctx, op, "node:"+nodes[i].String(), msg); err != nil {
			t.Fatal(err)
		}
	}
	// Two previously unknown aliases turn out to be the same host. Neither may
	// overwrite the other's reservation or mutate the shared tunnel.
	var wg sync.WaitGroup
	for _, id := range ops {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := st.ReserveOperationNodes(ctx, id, nodes); !errors.Is(err, operations.ErrOperationBusy) {
				t.Errorf("collision allowed: %v", err)
			}
		}()
	}
	wg.Wait()
	for i, node := range nodes {
		got, err := st.ActiveOperation(ctx, node)
		if err != nil || got.ID != ops[i] {
			t.Fatal(got, err)
		}
	}
}

func TestSharedOperationLocksEveryParticipant(t *testing.T) {
	_, st := newTestStores(t)
	ctx := context.Background()
	a, b, c := util.New(), util.New(), util.New()
	id := util.New()
	first := operations.SettingsUpdate{OperationID: id, NodeID: a}.Message(operations.SettingsApply)
	first.Type = operations.RestartVPN
	op := operations.Operation{ID: id, NodeID: a, Initiator: util.New(), Kind: "cascade.update", LockNodeIDs: []util.UUID{b, c, a, b}}
	if err := st.StartOperation(ctx, op, "node:"+a.String(), first); err != nil {
		t.Fatal(err)
	}
	for _, node := range []util.UUID{a, b, c} {
		if got, err := st.ActiveOperation(ctx, node); err != nil || got.ID != id {
			t.Fatalf("lock %s: %+v %v", node, got, err)
		}
		other := operations.Operation{ID: util.New(), NodeID: node, Initiator: util.New()}
		msg := operations.SettingsUpdate{OperationID: other.ID, NodeID: node}.Message(operations.SettingsApply)
		msg.Type = operations.RestartVPN
		if err := st.StartOperation(ctx, other, "node:"+node.String(), msg); !errors.Is(err, operations.ErrOperationBusy) {
			t.Fatalf("concurrent edit allowed: %v", err)
		}
	}
	if err := st.Complete(ctx, first, operations.Result{Status: queue.StatusFailed, OperationState: "restore_failed", KeepOperationLock: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ActiveOperation(ctx, b); err != nil {
		t.Fatal("failed restoration released exit", err)
	}
	// Simulate a confirmed successful recovery, preserving the normal journal path.
	if _, err := st.db.Exec(`update server_operations set lock_key=null,state='restored' where id=?`, id); err != nil {
		t.Fatal(err)
	}
	other := operations.Operation{ID: util.New(), NodeID: b, Initiator: util.New()}
	msg := operations.SettingsUpdate{OperationID: other.ID, NodeID: b}.Message(operations.SettingsApply)
	msg.Type = operations.RestartVPN
	if err := st.StartOperation(ctx, other, "node:"+b.String(), msg); err != nil {
		t.Fatalf("completed operation did not release resources: %v", err)
	}
}
