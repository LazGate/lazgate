package transport

import (
	"context"
	queue "laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"path/filepath"
	"testing"
)

func TestNetworkOperationRetainsResolvedDraftForRollback(t *testing.T) {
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
	p := operations.SettingsUpdate{OperationID: util.New(), NodeID: util.New(), Initiator: util.New(), Network: &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6Auto}}
	first := p.Message(operations.SettingsNetwork)
	if err = st.StartOperation(ctx, operations.Operation{ID: p.OperationID, NodeID: p.NodeID, Initiator: p.Initiator, Kind: "hysteria2.update"}, "node:"+p.NodeID.String(), first); err != nil {
		t.Fatal(err)
	}
	p.ResolvedDDNS = &ddns.Installation{EntryID: util.New(), Subdomain: "silver", IPMode: "v4", IPv4: "8.8.8.8"}
	next := p.Message(operations.SettingsDNS)
	if err = st.Complete(ctx, first, operations.Result{Status: queue.StatusApplied, Next: []queue.Message{next}}); err != nil {
		t.Fatal(err)
	}
	rollback := p.Message(operations.SettingsRollback)
	if err = st.Complete(ctx, next, operations.Result{Status: queue.StatusFailed, Next: []queue.Message{rollback}}); err != nil {
		t.Fatal(err)
	}
	if err = st.Complete(ctx, rollback, operations.Result{Status: queue.StatusApplied, OperationState: "restored"}); err != nil {
		t.Fatal(err)
	}
	draft, err := st.OperationDraft(ctx, p.OperationID)
	if err != nil || draft.ResolvedDDNS == nil || draft.ResolvedDDNS.IPv4 != "8.8.8.8" {
		t.Fatal("resolved state lost", draft, err)
	}
}
