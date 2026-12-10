package transport

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/updates"
	"laz/internal/server/storage/securequeue"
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

func TestCatalogAndReleaseNotificationsSurviveRestart(t *testing.T) {
	raw, store := newTestStores(t)
	testCatalogAndReleaseNotifications(t, raw, store)
}
func testCatalogAndReleaseNotifications(t *testing.T, raw *queue.SQLStore, store *Store) {
	ctx := t.Context()
	const base = "https://mirror.test"
	checked := time.Now().UnixMilli()
	if err := store.SaveCatalog(ctx, base, updates.Catalog{CheckedMS: checked, Panel: updates.PanelSummary{Available: "v1.2.0"}, Releases: []updates.Release{{Version: "v1.2.0"}}}); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveCatalogError(ctx, base, "unreachable"); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(raw, "")
	if err != nil {
		t.Fatal(err)
	}
	cat, err := reopened.LoadCatalog(ctx, base)
	if err != nil || cat.CheckedMS != checked || cat.Error != "unreachable" || cat.Panel.Available != "v1.2.0" || len(cat.Releases) != 1 || cat.Releases[0].Version != "v1.2.0" {
		t.Fatal(cat, err)
	}
	a, b := util.New(), util.New()
	readErr := errors.New("recipient scan failed")
	store.SetReleaseRecipients(func() ([]util.UUID, error) { return []util.UUID{a}, readErr })
	if err := store.NotifyRelease(ctx, "1.2.0"); !errors.Is(err, readErr) {
		t.Fatal(err)
	}
	if page, err := store.ListNotifications(ctx, a, false, 0); err != nil || len(page.Items) != 0 {
		t.Fatal(page, err)
	}
	store.SetReleaseRecipients(func() ([]util.UUID, error) { return []util.UUID{a, b}, nil })
	newcomer := util.New()
	reopened.SetReleaseRecipients(func() ([]util.UUID, error) { return []util.UUID{a, b, newcomer}, nil })
	if err := store.NotifyRelease(ctx, "1.2.0"); err != nil {
		t.Fatal(err)
	}
	if err := store.ReadNotifications(ctx, a, util.UUID{}); err != nil {
		t.Fatal(err)
	}
	if page, err := reopened.ListNotifications(ctx, newcomer, false, 0); err != nil || len(page.Items) != 0 {
		t.Fatal(page, err)
	}
	if err := reopened.NotifyRelease(ctx, "1.2.0"); err != nil {
		t.Fatal(err)
	}
	for _, admin := range []util.UUID{a, b, newcomer} {
		page, err := reopened.ListNotifications(ctx, admin, false, 0)
		if err != nil || len(page.Items) != 1 || page.Items[0].Read != (admin == a) || page.Items[0].Subject != "1.2.0" {
			t.Fatal(page, err)
		}
	}
	if err := reopened.cleanupNotifications(ctx, time.Now().Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := reopened.NotifyRelease(ctx, "1.2.0"); err != nil {
		t.Fatal(err)
	}
	if page, err := reopened.ListNotifications(ctx, a, false, 0); err != nil || len(page.Items) != 0 {
		t.Fatal("expired release announcement recreated", page, err)
	}

}

func TestBatchAdmissionIsAtomic(t *testing.T) {
	_, st := newTestStores(t)
	item := func() operations.ReleaseOperation {
		id := util.New()
		return operations.ReleaseOperation{Op: operations.Operation{ID: id, NodeID: util.New(), Kind: "release.vps", Initiator: util.New()}, Update: operations.ReleaseUpdate{OperationID: id, Plan: updates.Plan{ID: id, Inventory: updates.Inventory{HostID: util.New()}}, StartedAt: time.Now()}}
	}
	a, b := item(), item()
	b.Update.PanelOperation = a.Op.ID
	conflict := b
	conflict.Update.Plan.Inventory.HostID = a.Update.Plan.Inventory.HostID
	if err := st.StartReleaseOperations(t.Context(), []operations.ReleaseOperation{a, conflict}); err == nil {
		t.Fatal("conflicting host was accepted")
	}
	ops, err := st.ListOperations(t.Context(), util.UUID{})
	if err != nil || len(ops) != 0 {
		t.Fatal(ops, err)
	}
	for i := range 2 {
		err := st.StartReleaseOperations(t.Context(), []operations.ReleaseOperation{a, b})
		if (err == nil) != (i == 0) {
			t.Fatal(i, err)
		}
	}
	ops, err = st.ListOperations(t.Context(), util.UUID{})
	if err != nil || len(ops) != 2 {
		t.Fatal(ops, err)
	}
}

func TestCoLocatedBatchTransfersHostReservationAfterPanelRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restart.db")
	const key = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	open := func() (*queue.SQLStore, *Store, queue.Store) {
		raw, e := queue.OpenSQLite(path)
		if e != nil {
			t.Fatal(e)
		}
		st, e := New(raw, key)
		if e != nil {
			t.Fatal(e)
		}
		protected, e := securequeue.WrapSecrets(raw, key)
		if e != nil {
			t.Fatal(e)
		}
		return raw, st, protected
	}
	raw, st, _ := open()
	host, node, owner := util.New(), util.New(), util.New()
	item := func(kind string) operations.ReleaseOperation {
		id := util.New()
		return operations.ReleaseOperation{Op: operations.Operation{ID: id, NodeID: id, NodeName: kind, Kind: kind, Initiator: owner, LockNodeIDs: []util.UUID{node}}, Update: operations.ReleaseUpdate{OperationID: id, Plan: updates.Plan{ID: id, NodeIDs: []util.UUID{node}, Inventory: updates.Inventory{HostID: host}, Release: updates.Release{Version: "1.2.0"}}, StartedAt: time.Now()}}
	}
	panel, vps := item("release.lazgate"), item("release.vps")
	vps.Op.NodeID = node
	vps.Update.NodeID = node
	vps.Update.PanelOperation = panel.Op.ID
	vps.Update.CoLocated = true
	ctx := t.Context()
	if err := st.StartReleaseOperations(ctx, []operations.ReleaseOperation{panel, vps}); err != nil {
		t.Fatal(err)
	}
	raw.Close()
	reopened, st, protected := open()
	defer reopened.Close()
	jobs, err := protected.LeasePending(ctx, queue.ServerActorID, 2, time.Minute, operations.ExpirationPolicy())
	if err != nil || len(jobs) != 2 {
		t.Fatal(jobs, err)
	}
	var child operations.ReleaseUpdate
	for _, m := range jobs {
		var p operations.ReleaseUpdate
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			t.Fatal(err)
		}
		if p.OperationID == panel.Op.ID {
			if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusApplied}); err != nil {
				t.Fatal(err)
			}
		} else {
			child = p
		}
	}
	if child.PanelOperation != panel.Op.ID || child.Plan.Release.Version != "1.2.0" {
		t.Fatal(child)
	}
	competitor := item("release.vps")
	competitor.Op.LockNodeIDs = nil // Check the physical host reservation independently.
	if err := st.StartReleaseOperations(ctx, []operations.ReleaseOperation{competitor}); !errors.Is(err, operations.ErrOperationBusy) {
		t.Fatal("host reservation lost before child admission", err)
	}
	var reservedBy util.UUID
	if err := reopened.DB().QueryRow("select operation_id from server_operation_resources where node_id=?", node).Scan(&reservedBy); err != nil || reservedBy != child.OperationID {
		t.Fatal("node reservation not transferred", reservedBy, err)
	}
	for range 2 {
		if err := st.ReserveReleaseHost(ctx, child); err != nil {
			t.Fatal(err)
		}
	}
	op, err := st.ActiveOperation(ctx, node)
	if err != nil || op.ID != vps.Op.ID {
		t.Fatal(op, err)
	}
}
