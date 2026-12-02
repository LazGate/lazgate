package transport

import (
	"context"
	"encoding/json"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"testing"
	"time"
)

func TestDNSExpiryAndRetryPreserveProgress(t *testing.T) {
	for _, step := range []string{operations.SettingsDNS, operations.SettingsDNSWait, operations.SettingsCleanup} {
		t.Run(step, func(t *testing.T) {
			rawStore, err := queue.OpenSQLite(t.TempDir() + "/queue.db")
			if err != nil {
				t.Fatal(err)
			}
			defer rawStore.Close()
			st, err := New(rawStore, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			p := operations.SettingsUpdate{OperationID: util.New(), Initiator: util.New(), NodeID: util.New(), Network: &provisioning.NetworkSettings{}, ResolvedDDNS: &ddns.Installation{EntryID: util.New(), Subdomain: "vpn", IPMode: "v4", IPv4: "8.8.8.8"}, DNSDeadlineMS: 1}
			first := p.Message(operations.SettingsNetwork)
			if err := st.StartOperation(ctx, operations.Operation{ID: p.OperationID, Initiator: p.Initiator, NodeID: p.NodeID, Kind: "hysteria2.update"}, "node:"+p.NodeID.String(), first); err != nil {
				t.Fatal(err)
			}
			next := p.Message(step)
			next.ExpirationBase = time.Now().Add(-operations.SettingsStepLifetime - time.Second)
			if err := st.Complete(ctx, first, operations.Result{Status: queue.StatusApplied, Next: []queue.Message{next}}); err != nil {
				t.Fatal(err)
			}
			if err := st.CleanupOperations(ctx, time.Hour); err != nil {
				t.Fatal(err)
			}
			op, err := st.GetOperation(ctx, p.OperationID)
			if err != nil || op.State != "failed" || op.CurrentStep != step {
				t.Fatal("DNS expiry started rollback", op, err)
			}
			if _, err = st.ActiveOperation(ctx, p.NodeID); err != nil {
				t.Fatal("lost lock", err)
			}
			if err = st.RetryDNS(ctx, p.OperationID); err != nil {
				t.Fatal(err)
			}
			op, err = st.GetOperation(ctx, p.OperationID)
			if err != nil || op.State != "running" || op.CurrentStep != step {
				t.Fatal(op, err)
			}
			var raw string
			var message util.UUID
			if err = st.queryRow(ctx, st.bind("select draft,current_message_id from server_operations where id=?"), p.OperationID).Scan(&raw, &message); err != nil {
				t.Fatal(err)
			}
			if message == next.ID {
				t.Fatal("retry reused terminal message")
			}
			plain, err := st.box.Decrypt([]byte(raw))
			if err != nil {
				t.Fatal(err)
			}
			var restored operations.SettingsUpdate
			if err = json.Unmarshal(plain, &restored); err != nil || restored.ResolvedDDNS == nil || restored.ResolvedDDNS.IPv4 != "8.8.8.8" || restored.DNSDeadlineMS <= time.Now().UnixMilli() {
				t.Fatal("lost resolved draft", err)
			}
			if err = st.RetryDNS(ctx, p.OperationID); err == nil {
				t.Fatal("concurrent retry accepted")
			}
		})
	}
}
