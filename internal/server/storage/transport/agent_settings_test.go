package transport

import (
	"context"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"testing"
	"time"
)

func TestAgentSettingsJournalACKAndExpiry(t *testing.T) {
	for _, expire := range []bool{false, true} {
		t.Run(map[bool]string{false: "ack", true: "expiry"}[expire], func(t *testing.T) {
			tr, st := newTestStores(t)
			ctx := context.Background()
			id := util.New()
			msg := queue.Message{ID: id, ActorID: queue.ServerActorID, Type: operations.ApplyAgentSettings, Payload: []byte(`{}`), AvailableAt: time.Now(), ExpirationBase: time.Now()}
			p := model.PendingAgentSettings{NodeID: util.New(), NodeName: "test"}
			if err := st.EnqueueAgentSettings(ctx, msg, p); err != nil {
				t.Fatal(err)
			}
			if err := st.EnqueueAgentSettings(ctx, msg, p); err != nil {
				t.Fatal("repeat", err)
			}
			op, err := st.GetOperation(ctx, id)
			if err != nil || op.State != "waiting" {
				t.Fatal(op, err)
			}
			if _, err := st.ActiveOperation(ctx, p.NodeID); err != storageerrors.ErrNotFound {
				t.Fatal("agent settings blocked VPN operation", err)
			}
			if expire {
				if _, err = tr.DB().Exec(`update transport_outbox_messages set expiration_base_ms=? where id=?`, time.Now().Add(-operations.AgentSettingsCommandLifetime-time.Second).UnixMilli(), id.Bytes()); err != nil {
					t.Fatal(err)
				}
				if err = tr.RequeueExpiredLeases(ctx, queue.ServerActorID, operations.ExpirationPolicy()); err != nil {
					t.Fatal(err)
				}
				if err = st.CleanupOperations(ctx, model.OperationJournalRetention); err != nil {
					t.Fatal(err)
				}
				op, err = st.GetOperation(ctx, id)
				if err != nil || op.State != "failed" || len(op.Steps) != 1 || op.Steps[0].State != "expired" {
					t.Fatal("false expiry success", op, err)
				}
			} else {
				if err = st.Complete(ctx, msg, operations.Result{Status: queue.StatusApplied}); err != nil {
					t.Fatal(err)
				}
				op, err = st.GetOperation(ctx, id)
				if err != nil || op.State != "done" {
					t.Fatal(op, err)
				}
			}
		})
	}
}
