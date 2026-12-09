package transport

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stoppedContinuation(t *testing.T, st *Store, node util.UUID, lock string) (operations.Operation, queue.Message) {
	t.Helper()
	op := operations.Operation{ID: util.New(), NodeID: node, Initiator: util.New(), Kind: "hysteria2.install"}
	m := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.install.write_config", Payload: []byte(`{"operation_id":"` + op.ID.String() + `","state":{}}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err := st.StartOperation(context.Background(), op, lock, m); err != nil {
		t.Fatal(err)
	}
	if err := st.Complete(context.Background(), m, operations.Result{Status: queue.StatusFailed, PublicReason: "fixture failure"}); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetOperation(context.Background(), op.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got, m
}

func TestNewAdmissionDoesNotDecideRemoteOwnership(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	old, _ := stoppedContinuation(t, st, util.New(), "host:192.0.2.9")
	stoppedContinuation(t, st, util.New(), "host:192.0.2.9")
	// Admission never proves that another operation reached the VPS. The worker
	// checks the actual marker before any resumed action.
	if err := st.ContinueOperation(ctx, old.ID, old.Initiator, old.AttemptID); err != nil {
		t.Fatal(err)
	}
}

func TestMarkerMetadataDoesNotLetContinuationClaimMissingMarker(t *testing.T) {
	ctx := context.Background()
	raw, st := continuationStores(t)
	op := operations.Operation{ID: util.New(), NodeID: util.New(), Initiator: util.New(), Kind: "hysteria2.install"}
	m := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.install.write_config", Payload: []byte(`{"state":{}}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err := st.StartOperation(ctx, op, "host:marker-fixture", m); err != nil {
		t.Fatal(err)
	}
	meta, err := st.MarkerOperation(ctx, m.ID)
	if err != nil || meta.ID != op.ID || !meta.Initial {
		t.Fatal(meta, err)
	}
	if err = st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed}); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetOperation(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.ContinueOperation(ctx, op.ID, op.Initiator, got.AttemptID); err != nil {
		t.Fatal(err)
	}
	var current util.UUID
	if err = raw.DB().QueryRow("select current_message_id from server_operations where id=?", op.ID).Scan(&current); err != nil {
		t.Fatal(err)
	}
	meta, err = st.MarkerOperation(ctx, current)
	if err != nil || meta.ID != op.ID || meta.Initial {
		t.Fatal(meta, err)
	}
	var count int
	if err = raw.DB().QueryRow("select count(*) from sqlite_master where name in ('server_operation_heads','server_operation_scopes')").Scan(&count); err != nil || count != 0 {
		t.Fatal("obsolete ownership tables remain", count, err)
	}
}

func TestContinuationFencesOldAttemptAndKeepsHistory(t *testing.T) {
	ctx := context.Background()
	raw, st := continuationStores(t)
	op, old := stoppedContinuation(t, st, util.New(), "node:attempt-fixture")
	if err := st.ContinueOperation(ctx, op.ID, op.Initiator, op.AttemptID); err != nil {
		t.Fatal(err)
	}
	current, err := st.GetOperation(ctx, op.ID)
	if err != nil || len(current.Attempts) != 2 || current.AttemptID == op.AttemptID {
		t.Fatal(current, err)
	}
	// Simulate an old queue delivery whose terminal row was accidentally requeued.
	if _, err = raw.DB().Exec("update transport_outbox_messages set status='pending' where id=?", old.ID); err != nil {
		t.Fatal(err)
	}
	next := old
	next.ID = util.New()
	next.Type = "hysteria.install.done"
	if err = st.Complete(ctx, old, operations.Result{Status: queue.StatusApplied, Next: []queue.Message{next}}); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = raw.DB().QueryRow("select count(*) from transport_outbox_messages where id=?", next.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
	// Finish attempt two, then replay an HTTP command referring to attempt one.
	var active util.UUID
	if err = raw.DB().QueryRow("select current_message_id from server_operations where id=?", op.ID).Scan(&active); err != nil {
		t.Fatal(err)
	}
	m := old
	m.ID = active
	if err = st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed}); err != nil {
		t.Fatal(err)
	}
	if err = st.ContinueOperation(ctx, op.ID, op.Initiator, op.AttemptID); err == nil {
		t.Fatal("stale HTTP command accepted")
	}
	got, err := st.GetOperation(ctx, op.ID)
	if err != nil || len(got.Attempts) != 2 || len(got.Steps) != 2 {
		t.Fatal(got, err)
	}
}

func TestFirewallTransitContinuationAfterConflict(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	op := operations.Operation{ID: util.New(), NodeID: util.New(), Initiator: queue.ServerActorID, Kind: operations.FirewallTransitReconcile}
	payload, err := json.Marshal(map[string]util.UUID{"operation_id": op.ID, "node_id": op.NodeID})
	if err != nil {
		t.Fatal(err)
	}
	first := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: op.Kind, Payload: payload,
		Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err := st.StartOperation(ctx, op, "node:"+op.NodeID.String(), first); err != nil {
		t.Fatal(err)
	}

	blocked := true
	monitor := operations.FirewallTransitMonitor{
		GetNode: func(id util.UUID) (model.Node, error) {
			return model.Node{ID: id, Type: model.NodeTypeNativeMasque, Status: model.StatusActive}, nil
		},
		Checks: map[model.NodeType]operations.FirewallTransitCheck{
			model.NodeTypeNativeMasque: func(_ context.Context, id util.UUID, apply bool) (bool, error) {
				if id != op.NodeID || !apply {
					t.Fatalf("incorrect reconciliation input: %v %v", id, apply)
				}
				if blocked {
					return false, errors.New("fixture routing conflict")
				}
				return true, nil
			},
		},
	}
	finish := func(msg queue.Message, want queue.Status) {
		t.Helper()
		result, err := monitor.Handle(ctx, msg)
		if err != nil || result.Status != want {
			t.Fatal(result, err)
		}
		if err := st.Complete(ctx, msg, result); err != nil {
			t.Fatal(err)
		}
	}
	finish(first, queue.StatusFailed)
	failed, err := st.GetOperation(ctx, op.ID)
	if err != nil || !failed.Continuation.Available {
		t.Fatal(failed, err)
	}
	blocked = false
	if err := st.ContinueOperation(ctx, op.ID, util.New(), failed.AttemptID); err != nil {
		t.Fatal(err)
	}
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := st.continuationCheckpoint(ctx, tx, failed)
	tx.Rollback()
	if err != nil || next.ID == first.ID || next.Type != first.Type {
		t.Fatal(next, err)
	}
	finish(next, queue.StatusApplied)
	got, err := st.GetOperation(ctx, op.ID)
	if err != nil || got.State != "done" || len(got.Attempts) != 2 {
		t.Fatal(got, err)
	}
}

func TestDifferentOperationTypeDoesNotInvalidateInstallMarker(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	node := util.New()
	old, _ := stoppedContinuation(t, st, node, "host:192.0.2.10")
	p := operations.SettingsUpdate{OperationID: util.New(), NodeID: node, Initiator: util.New()}
	if err := st.StartOperation(ctx, operations.Operation{ID: p.OperationID, NodeID: node, Initiator: p.Initiator, Kind: "hysteria2.update"}, "node:"+node.String(), p.Message(operations.SettingsCheck)); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetOperation(ctx, old.ID)
	if err != nil || !got.Continuation.Available {
		t.Fatal(got.Continuation, err)
	}
}

func continuationStores(t *testing.T) (*queue.SQLStore, *Store) {
	raw, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "continuation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	st, err := New(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	return raw, st
}

func TestConcurrentContinuationCreatesOnlyOneAttempt(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	op, _ := stoppedContinuation(t, st, util.New(), "host:concurrent")
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { results <- st.ContinueOperation(ctx, op.ID, op.Initiator, op.AttemptID) }()
	}
	success := 0
	for i := 0; i < 2; i++ {
		if <-results == nil {
			success++
		}
	}
	if success != 1 {
		t.Fatalf("accepted %d simultaneous attempts", success)
	}
	got, err := st.GetOperation(ctx, op.ID)
	if err != nil || len(got.Attempts) != 2 {
		t.Fatal(got.Attempts, err)
	}
}

func TestContinuationRetainsSnapshotAndRenewsDeadline(t *testing.T) {
	ctx := context.Background()
	raw, st := continuationStores(t)
	op, m := stoppedContinuation(t, st, util.New(), "host:deadline")
	var envelope map[string]any
	if err := json.Unmarshal(m.Payload, &envelope); err != nil {
		t.Fatal(err)
	}
	envelope["snapshot"] = map[string]any{"facts": []any{}}
	m.Payload, _ = json.Marshal(envelope)
	tx, err := raw.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Save the pre-failure checkpoint while preserving the original lock.
	if _, err = tx.Exec("update server_operations set lock_key=? where id=?", "host:deadline", op.ID); err != nil {
		t.Fatal(err)
	}
	if err = st.saveContinuationCheckpoint(ctx, tx, op.ID, m); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if err = st.ContinueOperation(ctx, op.ID, op.Initiator, op.AttemptID); err != nil {
		t.Fatal(err)
	}
	tx, err = raw.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	saved, _, err := st.continuationCheckpoint(ctx, tx, op)
	if err != nil || saved.ExpirationBase.Before(m.ExpirationBase) || saved.ID == m.ID || !strings.Contains(string(saved.Payload), "snapshot") {
		t.Fatal("lost checkpoint semantics", err)
	}
}

func TestCleanupResultReceiptSurvivesAttemptAndFencesLateWriter(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	op := operations.Operation{ID: util.New(), NodeID: util.New(), Initiator: util.New(), Kind: "vpn.cleanup"}
	installation := util.New()
	m := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.uninstall.cleanup", Payload: []byte(`{"state":{}}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err := st.StartOperation(ctx, op, "node:receipt", m); err != nil {
		t.Fatal(err)
	}
	if err := st.RecordCleanupReceipt(ctx, m.ID, installation); err != nil {
		t.Fatal(err)
	}
	if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true}); err != nil {
		t.Fatal(err)
	}
	current, err := st.GetOperation(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = st.ContinueOperation(ctx, op.ID, op.Initiator, current.AttemptID); err != nil {
		t.Fatal(err)
	}
	current, err = st.GetOperation(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := st.continuationCheckpoint(ctx, tx, current)
	tx.Rollback()
	if err != nil {
		t.Fatal(err)
	}
	observed, err := st.CleanupReceipt(ctx, next.ID, installation)
	if err != nil || !observed {
		t.Fatal(observed, err)
	}
	if err = st.RecordCleanupReceipt(ctx, m.ID, installation); err == nil {
		t.Fatal("late attempt acknowledged")
	}
}

func TestEditInstallationInputDoesNotStartAttemptOrOverwriteHistory(t *testing.T) {
	ctx := context.Background()
	raw, st := continuationStores(t)
	op := operations.Operation{ID: util.New(), NodeID: util.New(), Initiator: util.New(), Kind: "hysteria2.install"}
	payload := []byte(`{"state":{"installation_id":"` + util.New().String() + `","input":{"node_name":"before"}}}`)
	m := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.install.write_config", Payload: payload, Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err := st.StartOperation(ctx, op, "host:edit", m); err != nil {
		t.Fatal(err)
	}
	if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed}); err != nil {
		t.Fatal(err)
	}
	current, err := st.GetOperation(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = st.EditInstallationInput(ctx, op.ID, current.AttemptID, func(kind string, m queue.Message) (queue.Message, error) {
		return operations.EditInstallationInput(m, func(input json.RawMessage, _ *provisioning.SSHConfig) (json.RawMessage, error) {
			return []byte(`{"node_name":"after"}`), nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	after, edited, err := st.InstallationInput(ctx, op.ID)
	if err != nil || after.AttemptID != current.AttemptID || len(after.Attempts) != 1 || after.State != "failed" {
		t.Fatal(after, err)
	}
	if !strings.Contains(string(edited.Payload), "after") {
		t.Fatal(string(edited.Payload))
	}
	var count int
	if err = raw.DB().QueryRow("select count(*) from transport_outbox_messages").Scan(&count); err != nil {
		t.Fatal(err)
	}
	// A later click still creates a single new attempt from the edited checkpoint.
	if err = st.ContinueOperation(ctx, op.ID, op.Initiator, current.AttemptID); err != nil {
		t.Fatal(err)
	}
	if err = st.EditInstallationInput(ctx, op.ID, current.AttemptID, func(_ string, m queue.Message) (queue.Message, error) { return m, nil }); err == nil {
		t.Fatal("edited a running attempt")
	}
}

func TestSSHFailureBeforeClaimAllowsFirstMarkerAfterContinuation(t *testing.T) {
	ctx := context.Background()
	raw, st := continuationStores(t)
	op, _ := stoppedContinuation(t, st, util.New(), "host:unreachable")
	if err := st.ContinueOperation(ctx, op.ID, op.Initiator, op.AttemptID); err != nil {
		t.Fatal(err)
	}
	var message util.UUID
	if err := raw.DB().QueryRow("select current_message_id from server_operations where id=?", op.ID).Scan(&message); err != nil {
		t.Fatal(err)
	}
	meta, err := st.MarkerOperation(ctx, message)
	if err != nil || !meta.CanClaim {
		t.Fatal(meta, err)
	}
	if err = st.StartMarkerClaim(ctx, message); err != nil {
		t.Fatal(err)
	}
	meta, err = st.MarkerOperation(ctx, message)
	if err != nil || meta.CanClaim {
		t.Fatal("claim may be recreated", meta, err)
	}
}

func TestDeliveredCleanupReceiptCreatesOneConfirmationRun(t *testing.T) {
	ctx := context.Background()
	_, store := continuationStores(t)
	op := operations.Operation{ID: util.New(), NodeID: util.New(), Initiator: util.New(), Kind: "vpn.cleanup"}
	message := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.uninstall.cleanup", Payload: []byte(`{"state":{}}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err := store.StartOperation(ctx, op, "node:receipt", message); err != nil {
		t.Fatal(err)
	}
	installation := util.New()
	if err := store.CheckCleanupReceiptOperation(ctx, op.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.CheckCleanupReceiptOperation(ctx, util.New()); err == nil {
		t.Fatal("unknown operation passed the delivery probe")
	}
	receipt := provisioning.CleanupResult{Operation: op.ID, Installation: installation, StartedAtMS: time.Now().UnixMilli()}
	for _, name := range []string{"resources", "shared", "account"} {
		if err := store.ReceiveCleanupReceipt(ctx, receipt); err == nil {
			t.Fatal("incomplete receipt accepted")
		}
		if observed, err := store.OperationCleanupObserved(ctx, message.ID); err != nil || observed {
			t.Fatal("incomplete receipt persisted", err)
		}
		receipt.Checkpoints = append(receipt.Checkpoints, provisioning.CleanupCheckpoint{ID: util.New(), Name: name, Started: 100, Finished: 200})
	}
	for i := 0; i < 2; i++ {
		if err := store.ReceiveCleanupReceipt(ctx, receipt); err != nil {
			t.Fatal(err)
		}
	}
	result, err := store.GetOperation(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Actions) != 5 || result.Actions[3].Step != result.Actions[4].Step {
		t.Fatal("missing or duplicate confirmation run", result.Actions)
	}
	if ok, err := store.OperationCleanupObserved(ctx, message.ID); !ok || err != nil {
		t.Fatal("receipt unavailable to the worker", err)
	}
}
