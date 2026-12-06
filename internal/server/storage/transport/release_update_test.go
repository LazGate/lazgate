package transport

import (
	"context"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"path/filepath"
	"testing"
	"time"
)

func TestReleaseOperationHasDurableLinksForEveryNode(t *testing.T) {
	raw, e := queue.OpenSQLite(filepath.Join(t.TempDir(), "updates.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer raw.Close()
	st, e := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if e != nil {
		t.Fatal(e)
	}
	ctx := context.Background()
	first, second := util.New(), util.New()
	id := util.New()
	msg := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: operations.ReleaseLaunch, Payload: []byte(`{}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	op := operations.Operation{ID: id, NodeID: first, NodeName: "shared host", Kind: "release.vps", Initiator: util.New(), LockNodeIDs: []util.UUID{first, second}}
	if e = st.StartOperation(ctx, op, "release-host:test", msg); e != nil {
		t.Fatal(e)
	}
	for _, node := range []util.UUID{first, second} {
		items, e := st.ListOperations(ctx, node)
		if e != nil || len(items) != 1 || items[0].ID != id {
			t.Fatalf("missing shared operation: %v %v", items, e)
		}
	}
	if _, e = raw.DB().Exec("update server_operations set state='done',lock_key=null where id=?", id); e != nil {
		t.Fatal(e)
	}
	if _, e = raw.DB().Exec("delete from server_operation_resources where operation_id=?", id); e != nil {
		t.Fatal(e)
	}
	items, e := st.ListOperations(ctx, second)
	if e != nil || len(items) != 1 || items[0].ID != id {
		t.Fatalf("history link lost: %v %v", items, e)
	}
	all, e := st.ListOperations(ctx, util.UUID{})
	if e != nil || len(all) != 1 {
		t.Fatalf("duplicate operation: %v %v", all, e)
	}
}

func TestFailedReleaseReservationRequiresAllNodesCleaned(t *testing.T) {
	ctx := context.Background()
	raw, e := queue.OpenSQLite(filepath.Join(t.TempDir(), "cleanup.db"))
	if e != nil {
		t.Fatal(e)
	}
	defer raw.Close()
	st, e := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if e != nil {
		t.Fatal(e)
	}
	first, second, release := util.New(), util.New(), util.New()
	message := func(kind string) queue.Message {
		return queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: kind, Payload: []byte(`{}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	}
	m := message(operations.ReleaseLaunch)
	if e = st.StartOperation(ctx, operations.Operation{Initiator: util.New(), ID: release, NodeID: first, Kind: "release.vps", LockNodeIDs: []util.UUID{first, second}}, "release:test", m); e != nil {
		t.Fatal(e)
	}
	if e = st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true, PublicReason: "fixture failure"}); e != nil {
		t.Fatal(e)
	}
	cleanup := func(node util.UUID, status queue.Status) {
		t.Helper()
		msg := message("hysteria.uninstall.cleanup")
		op := operations.Operation{Initiator: util.New(), ID: util.New(), NodeID: node, Kind: "vpn.cleanup"}
		if e = st.StartOperation(ctx, op, "cleanup:"+node.String(), msg); e != nil {
			t.Fatal(e)
		}
		if e = st.Complete(ctx, msg, operations.Result{Status: status}); e != nil {
			t.Fatal(e)
		}
	}
	locked := func(want bool) {
		t.Helper()
		var n int
		if e = raw.DB().QueryRow("select count(*) from server_operations where id=? and lock_key is not null", release).Scan(&n); e != nil || (n == 1) != want {
			t.Fatal("incorrect release reservation", n, e)
		}
	}
	cleanup(first, queue.StatusApplied)
	locked(true)
	// Journal retention must not erase the durable cleanup evidence.
	if _, e = raw.DB().Exec("delete from server_operations where kind='vpn.cleanup' and state='done'"); e != nil {
		t.Fatal(e)
	}
	cleanup(second, queue.StatusFailed)
	locked(true)
	// Reopen storage to prove that evidence survives a server restart.
	st, e = New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if e != nil {
		t.Fatal(e)
	}
	cleanup(second, queue.StatusApplied)
	locked(false)
	for _, node := range []util.UUID{first, second} {
		if e = st.StartOperation(ctx, operations.Operation{Initiator: util.New(), ID: util.New(), NodeID: node, Kind: "fixture"}, "next:"+node.String(), message("fixture")); e != nil {
			t.Fatal("cleaned node still blocked", e)
		}
	}
	op, e := st.GetOperation(ctx, release)
	if e != nil || op.State != "failed" {
		t.Fatal("cleanup changed failed release history", e)
	}
}
