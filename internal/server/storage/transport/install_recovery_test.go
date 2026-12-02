package transport

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
)

func TestPersistentBootstrapRetryPreservesSecretAndReservation(t *testing.T) {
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
	op := operations.Operation{ID: util.New(), Kind: "hysteria2.install", Initiator: util.New(), NodeName: "VPN"}
	node := util.New()
	if err = st.ReserveBootstrap(ctx, op, "host:test"); err != nil {
		t.Fatal(err)
	}
	seed := map[string]any{"node_id": node, "private_key": "bootstrap-canary"}
	if err = operations.EnqueueBootstrap(ctx, st, op, node, "hysteria", seed, provisioning.SSHConfig{Host: "192.0.2.1", Port: 22, User: "root", Password: "password-canary"}, false); err != nil {
		t.Fatal(err)
	}
	var draft string
	if err = raw.DB().QueryRow("select draft from server_operations where id=?", op.ID).Scan(&draft); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(draft, "canary") {
		t.Fatal("unencrypted checkpoint")
	}
	reopened, err := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	plain, err := reopened.box.Decrypt([]byte(draft))
	if err != nil {
		t.Fatal(err)
	}
	var checkpoint installationCheckpoint
	if err = json.Unmarshal(plain, &checkpoint); err != nil {
		t.Fatal(err)
	}
	msg := checkpoint.Message
	if err = reopened.Complete(ctx, msg, operations.Result{Status: queue.StatusFailed, PublicReason: "SSH unavailable"}); err != nil {
		t.Fatal(err)
	}
	if err = reopened.RetryInstallation(ctx, op.ID); err != nil {
		t.Fatal(err)
	}
	current, err := reopened.GetOperation(ctx, op.ID)
	if err != nil || current.State != "running" || current.NodeID != node {
		t.Fatalf("retry: %+v %v", current, err)
	}
	if err = reopened.RetryInstallation(ctx, op.ID); err == nil {
		t.Fatal("concurrent retry accepted")
	}
	var nextID util.UUID
	if err = raw.DB().QueryRow("select current_message_id,draft from server_operations where id=?", op.ID).Scan(&nextID, &draft); err != nil {
		t.Fatal(err)
	}
	if nextID == msg.ID {
		t.Fatal("retry reused execution attempt ID")
	}
	plain, _ = reopened.box.Decrypt([]byte(draft))
	if !strings.Contains(string(plain), "Payload") {
		t.Fatal("checkpoint lost message")
	}
	var cp installationCheckpoint
	json.Unmarshal(plain, &cp)
	var job operations.BootstrapJob
	json.Unmarshal(cp.Message.Payload, &job)
	if job.Access.Password != "password-canary" || !strings.Contains(string(job.Seed), "bootstrap-canary") {
		t.Fatal("retry lost credentials")
	}
	if err = reopened.CancelInstallation(ctx, op.ID); err != nil {
		t.Fatal(err)
	}
	cancelled, err := reopened.InstallationCancelled(ctx, nextID)
	if err != nil || !cancelled {
		t.Fatal("cancel request lost")
	}
	if err = reopened.Complete(ctx, cp.Message, operations.Result{Status: queue.StatusFailed, OperationState: "cancelled"}); err != nil {
		t.Fatal(err)
	}
	current, err = reopened.GetOperation(ctx, op.ID)
	if err != nil || current.State != "cancelled" {
		t.Fatal("cancel not persisted")
	}
	if err = reopened.RetryInstallation(ctx, op.ID); err != nil {
		t.Fatal(err)
	}
	current, err = reopened.GetOperation(ctx, op.ID)
	if err != nil || current.CancelRequested {
		t.Fatal("retry still cancelled")
	}
}

func TestACMEWaitRemainsVisibleAfterRestart(t *testing.T) {
	ctx := context.Background()
	raw, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "wait.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	const key = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	st, err := New(raw, key)
	if err != nil {
		t.Fatal(err)
	}
	op := operations.Operation{ID: util.New(), Kind: "hysteria2.install", NodeID: util.New(), Initiator: util.New()}
	m := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.install.certificate", Payload: []byte(`{}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err := st.StartOperation(ctx, op, "host:certificate-fixture", m); err != nil {
		t.Fatal(err)
	}
	retry := time.Now().Add(time.Hour).Truncate(time.Millisecond)
	if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusPending, RetryAt: retry, PublicReason: "ACME quota reached"}); err != nil {
		t.Fatal(err)
	}
	st, err = New(raw, key)
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.GetOperation(ctx, op.ID)
	if err != nil || got.State != "waiting" || got.RetryAtMS != retry.UnixMilli() || got.WaitReason != "ACME quota reached" {
		t.Fatal(got, err)
	}
}

func TestCancellationWakesDeferredInstallationWithoutStealingLease(t *testing.T) {
	for _, active := range []bool{false, true} {
		t.Run(map[bool]string{false: "deferred", true: "in flight"}[active], func(t *testing.T) {
			ctx := context.Background()
			raw, st := newTestStores(t)
			op := operations.Operation{ID: util.New(), Kind: "hysteria2.install", NodeID: util.New(), Initiator: util.New()}
			m := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.install.certificate", Payload: []byte(`{}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
			if err := st.StartOperation(ctx, op, "host:cancel-fixture", m); err != nil {
				t.Fatal(err)
			}
			if active {
				leased, err := raw.LeasePending(ctx, queue.ServerActorID, 1, time.Hour, operations.ExpirationPolicy())
				if err != nil || len(leased) != 1 {
					t.Fatal(leased, err)
				}
			} else {
				if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusPending, RetryAt: time.Now().Add(time.Hour), PublicReason: "ACME quota reached"}); err != nil {
					t.Fatal(err)
				}
			}
			drainWake(raw.OutboxWakeup())
			if err := st.CancelInstallation(ctx, op.ID); err != nil {
				t.Fatal(err)
			}
			requireWake(t, raw.OutboxWakeup())
			leased, err := raw.LeasePending(ctx, queue.ServerActorID, 1, time.Minute, operations.ExpirationPolicy())
			if err != nil {
				t.Fatal(err)
			}
			if active {
				if len(leased) != 0 {
					t.Fatal("stole active lease")
				}
			} else if len(leased) != 1 || leased[0].ID != m.ID {
				t.Fatal("deferred cancellation not runnable", leased)
			}
			got, err := st.GetOperation(ctx, op.ID)
			if err != nil || !got.CancelRequested || (got.State != "waiting" && got.State != "running") {
				t.Fatal("cancellation released operation before cleanup", got, err)
			}
		})
	}
}

func TestCompletionCannotPostponeRequestedCancellationForAnHour(t *testing.T) {
	ctx := context.Background()
	raw, st := newTestStores(t)
	op := operations.Operation{ID: util.New(), Kind: "hysteria2.install", NodeID: util.New(), Initiator: util.New()}
	m := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.install.certificate", Payload: []byte(`{}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err := st.StartOperation(ctx, op, "host:cancel-race", m); err != nil {
		t.Fatal(err)
	}
	leased, err := raw.LeasePending(ctx, queue.ServerActorID, 1, time.Hour, operations.ExpirationPolicy())
	if err != nil || len(leased) != 1 {
		t.Fatal(leased, err)
	}
	if err := st.CancelInstallation(ctx, op.ID); err != nil {
		t.Fatal(err)
	}
	// The handler had already checked cancellation and is saving an ACME wait.
	if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusPending, RetryAt: time.Now().Add(time.Hour), PublicReason: "ACME quota reached"}); err != nil {
		t.Fatal(err)
	}
	next, err := raw.NextOutboxWake(ctx, queue.ServerActorID, operations.ExpirationPolicy())
	if err != nil || next.After(time.Now().Add(16*time.Second)) {
		t.Fatal("cancellation postponed", next, err)
	}
}

func TestExpiredRemoteInstallationKeepsReservationUntilReconciliation(t *testing.T) {
	ctx := context.Background()
	raw, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "expired.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	op := operations.Operation{ID: util.New(), Kind: "hysteria2.install", NodeID: util.New(), Initiator: util.New()}
	payload, _ := json.Marshal(map[string]any{"operation_id": op.ID})
	msg := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.install.install_or_detect", Payload: payload, Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err = st.StartOperation(ctx, op, "host:remote-stage", msg); err != nil {
		t.Fatal(err)
	}
	if err = st.Complete(ctx, msg, operations.Result{Status: queue.StatusPending, RetryAt: time.Now().Add(time.Second), PublicReason: "Remote stage running"}); err != nil {
		t.Fatal(err)
	}
	expired := time.Now().Add(-operations.ExpirationPolicy().Lifetime(msg.Type) - time.Minute).UnixMilli()
	if _, err = raw.DB().Exec("update transport_outbox_messages set expiration_base_ms=? where id=?", expired, msg.ID.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err = st.CleanupOperations(ctx, 0); err != nil {
		t.Fatal(err)
	}
	var state, lock string
	if err = raw.DB().QueryRow("select state,lock_key from server_operations where id=?", op.ID.Bytes()).Scan(&state, &lock); err != nil {
		t.Fatal(err)
	}
	if state != "failed" || lock != "host:remote-stage" {
		t.Fatal("released an unobserved remote process", state, lock)
	}
	if err = st.RetryInstallation(ctx, op.ID); err != nil {
		t.Fatal("same operation cannot reconcile", err)
	}
	got, err := st.GetOperation(ctx, op.ID)
	if err != nil || got.NodeID != op.NodeID || got.State != "running" {
		t.Fatal(got, err)
	}
}
