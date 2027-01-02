package transport

import (
	"context"
	"encoding/json"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/amnezia"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/hysteria"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestUnregisteredInstallationCleanupReservesHostAndKeepsSecrets(t *testing.T) {
	for _, retained := range []bool{false, true} {
		for _, failedCleanup := range []bool{false, true} {
			name := map[bool]string{false: "released", true: "retained"}[retained] + "/" + map[bool]string{false: "cleanup success", true: "cleanup failure"}[failedCleanup]
			t.Run(name, func(t *testing.T) { testUnregisteredInstallationCleanup(t, retained, failedCleanup) })
		}
	}
}

func testUnregisteredInstallationCleanup(t *testing.T, retained, failedCleanup bool) {
	ctx := context.Background()
	raw, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "cleanup.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	const key = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"
	st, err := New(raw, key)
	if err != nil {
		t.Fatal(err)
	}
	node, instance, installation := util.New(), util.New(), util.New()
	source := operations.Operation{ID: util.New(), Kind: "amneziawg.install", NodeName: "unfinished", Initiator: util.New()}
	seed := amnezia.AWGState{Deadline: time.Now().Add(operations.AWGOperationLifetime), Input: amnezia.AWGInstallInput{SSHHost: "192.0.2.1", SSHPort: 22, NodeName: "unfinished"}, Identity: amnezia.InstallationIdentity{NodeID: node, NodeInstanceID: instance, InstallationID: installation, PrivateKey: "management-canary"}}
	if err = st.ReserveBootstrap(ctx, source, "host:192.0.2.1"); err != nil {
		t.Fatal(err)
	}
	if err = operations.EnqueueBootstrap(ctx, st, source, node, "awg", seed, provisioning.SSHConfig{Host: "192.0.2.1", Port: 22, User: "root", Password: "bootstrap-canary"}, false); err != nil {
		t.Fatal(err)
	}
	var encrypted string
	if err = raw.DB().QueryRow("select draft from server_operations where id=?", source.ID).Scan(&encrypted); err != nil {
		t.Fatal(err)
	}
	plain, err := st.box.Decrypt([]byte(encrypted))
	if err != nil {
		t.Fatal(err)
	}
	var cp installationCheckpoint
	if err = json.Unmarshal(plain, &cp); err != nil {
		t.Fatal(err)
	}
	cleanupID, principal := util.New(), util.New()
	var cleanup queue.Message
	builder := func(kind string, m queue.Message) (util.UUID, queue.Message, error) {
		payload, _, err := operations.InstallationCleanupSeed(m, kind)
		if err != nil {
			return util.UUID{}, queue.Message{}, err
		}
		target, err := amnezia.InstallationCleanupTarget(payload)
		if err != nil {
			return util.UUID{}, queue.Message{}, err
		}
		state, err := hysteria.PrepareInstallationCleanup(target)
		if err != nil {
			return util.UUID{}, queue.Message{}, err
		}
		if state.InstallationID != installation || state.Instance.SSHKey != "management-canary" {
			t.Fatal("checkpoint access lost")
		}
		state.EventPrincipal = principal
		cleanup = hysteria.NewHysteriaUninstallMessage(cleanupID, state)
		return node, cleanup, nil
	}
	if err = st.StartInstallationCleanup(ctx, source.ID, cleanupID, principal, builder); err == nil {
		t.Fatal("running install accepted")
	}
	// Fail after bootstrap, before registration: only the encrypted operation exists.
	next := amnezia.NewAWGInstallMessage(source.ID, seed)
	if err = st.Complete(ctx, cp.Message, operations.Result{Status: queue.StatusApplied, Next: []queue.Message{next}}); err != nil {
		t.Fatal(err)
	}
	if err = st.Complete(ctx, next, operations.Result{Status: queue.StatusFailed, PublicReason: "build failed", KeepOperationLock: retained}); err != nil {
		t.Fatal(err)
	}
	st, err = New(raw, key)
	if err != nil {
		t.Fatal(err)
	} // Recovery after restart.
	// Force an enqueue error after reservation transfer, then verify rollback.
	badBuilder := func(kind string, m queue.Message) (util.UUID, queue.Message, error) {
		target, first, err := builder(kind, m)
		first.ID = util.UUID{}
		return target, first, err
	}
	if err = st.StartInstallationCleanup(ctx, source.ID, cleanupID, principal, badBuilder); err == nil {
		t.Fatal("invalid queue message accepted")
	}
	var held string
	if err = raw.DB().QueryRow("select coalesce(lock_key,'') from server_operations where id=?", source.ID).Scan(&held); err != nil {
		t.Fatal(err)
	}
	beforeCleanup, e := st.GetOperation(ctx, source.ID)
	if e != nil || !beforeCleanup.CleanupOperationID.IsZero() {
		t.Fatal("failed enqueue invalidated checkpoint", e)
	}
	if (held != "") != retained {
		t.Fatal("failed enqueue changed source reservation")
	}
	if err = st.StartInstallationCleanup(ctx, source.ID, cleanupID, principal, builder); err != nil {
		t.Fatal(err)
	}
	queuedCleanup := cleanup
	got, err := st.GetOperation(ctx, cleanupID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != "vpn.cleanup" || got.NodeID != node || got.State != "running" {
		t.Fatalf("unexpected operation: %+v", got)
	}
	if err = st.RetryInstallation(ctx, source.ID); err == nil {
		t.Fatal("retry raced with cleanup")
	}
	if err = st.StartInstallationCleanup(ctx, source.ID, util.New(), principal, builder); err == nil {
		t.Fatal("duplicate cleanup accepted")
	}
	competitor := operations.Operation{ID: util.New(), Kind: "masque.install", NodeName: "competitor", Initiator: principal}
	if err = st.ReserveBootstrap(ctx, competitor, "host:192.0.2.1"); err == nil {
		t.Fatal("host reservation lost")
	}
	var payload []byte
	// Read by the operation's message ID, without decrypting the public journal.
	if err = raw.DB().QueryRow("select payload from transport_outbox_messages where id=(select current_message_id from server_operations where id=?)", cleanupID).Scan(&payload); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(payload), "canary") {
		t.Fatal("cleanup credentials were not encrypted")
	}
	public, _ := json.Marshal(got)
	if strings.Contains(string(public), "canary") {
		t.Fatal("secret exposed through operation API")
	}
	original, err := st.GetOperation(ctx, source.ID)
	if err != nil || original.State != "failed" {
		t.Fatal("source history changed", err)
	}
	// The rollback of a conflicting request must leave exactly one cleanup.
	var count int
	if err = raw.DB().QueryRow("select count(*) from server_operations where kind='vpn.cleanup'").Scan(&count); err != nil || count != 1 {
		t.Fatal("partial operation leaked", count, err)
	}
	// Completion frees the host but must never make the old checkpoint resumable.
	status, final := queue.StatusApplied, "done"
	if failedCleanup {
		status, final = queue.StatusFailed, "failed"
	}
	if err = st.Complete(ctx, queuedCleanup, operations.Result{Status: status}); err != nil {
		t.Fatal(err)
	}
	st, err = New(raw, key)
	if err != nil {
		t.Fatal(err)
	}
	original, err = st.GetOperation(ctx, source.ID)
	if err != nil || original.State != "failed" || original.CleanupOperationID != cleanupID {
		t.Fatal("cleanup tombstone/history lost", err)
	}
	if err = st.RetryInstallation(ctx, source.ID); err == nil || !strings.Contains(err.Error(), "cleanup was requested") {
		t.Fatal("cleaned checkpoint resumed", err)
	}
	got, err = st.GetOperation(ctx, cleanupID)
	if err != nil || got.State != final {
		t.Fatal("cleanup not completed", err)
	}
	if err = st.ReserveBootstrap(ctx, competitor, "host:192.0.2.1"); err != nil {
		t.Fatal("new installation blocked after cleanup", err)
	}

}

func TestFailedReinstallationCanBeCleanedAgain(t *testing.T) {
	for _, step := range []string{operations.ReinstallAccess, operations.ReinstallCleanup, operations.ReinstallVerify, operations.ReinstallPrefix + "hysteria.install.write_config"} {
		t.Run(step, func(t *testing.T) {
			ctx := context.Background()
			_, st := continuationStores(t)
			id, node := util.New(), util.New()
			p := operations.Reinstallation{OperationID: id, NodeID: node, Kind: "hysteria2.install", ReplacementID: util.New(), Target: operations.InstallationCleanupTarget{InstallationID: util.New()}, Inner: queue.Message{ID: util.New(), Type: "hysteria.install.write_config", Payload: []byte(`{"state":{"input":{}}}`)}}
			m := p.Message(step)
			if err := st.StartOperation(ctx, operations.Operation{ID: id, NodeID: node, Initiator: util.New(), Kind: "hysteria2.reinstall"}, "host:restart", m); err != nil {
				t.Fatal(err)
			}
			if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true}); err != nil {
				t.Fatal(err)
			}
			newID := util.New()
			builder := func(kind string, m queue.Message) (util.UUID, queue.Message, error) {
				if kind != "hysteria2.install" {
					t.Fatal(kind)
				}
				next := p
				next.OperationID = newID
				next.ReplacementID = util.New()
				return node, next.Message(operations.ReinstallAccess), nil
			}
			if err := st.StartReinstallation(ctx, id, newID, util.New(), builder); err != nil {
				t.Fatal(err)
			}
			if err := st.StartReinstallation(ctx, id, util.New(), util.New(), builder); err == nil {
				t.Fatal("duplicate accepted")
			}
			op, err := st.GetOperation(ctx, id)
			if err != nil || op.Continuation.Available {
				t.Fatal(op, err)
			}
		})
	}
}

func TestCleanupOnlyOfStoppedReinstallationPreservesLineage(t *testing.T) {
	for _, step := range []string{operations.ReinstallAccess, operations.ReinstallCleanup, operations.ReinstallVerify, operations.ReinstallPrefix + "hysteria.install.dns"} {
		ctx := context.Background()
		_, st := continuationStores(t)
		p := operations.Reinstallation{OperationID: util.New(), NodeID: util.New(), Kind: "hysteria2.install", ReplacementID: util.New(), Target: operations.InstallationCleanupTarget{InstallationID: util.New()}, Inner: queue.Message{ID: util.New(), Type: "hysteria.install.dns", Payload: []byte(`{"state":{"input":{}}}`)}}
		m := p.Message(step)
		if err := st.StartOperation(ctx, operations.Operation{ID: p.OperationID, NodeID: p.NodeID, Initiator: util.New(), Kind: "hysteria2.reinstall"}, "host:cleanup", m); err != nil {
			t.Fatal(err)
		}
		if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true}); err != nil {
			t.Fatal(err)
		}
		err := st.StartInstallationCleanup(ctx, p.OperationID, util.New(), util.New(), func(kind string, m queue.Message) (util.UUID, queue.Message, error) {
			var got operations.Reinstallation
			if e := json.Unmarshal(m.Payload, &got); e != nil {
				return util.UUID{}, queue.Message{}, e
			}
			if got.ReplacementID != p.ReplacementID || got.Target.InstallationID != p.Target.InstallationID {
				t.Fatal("lineage lost")
			}
			return p.NodeID, queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.uninstall.cleanup", Payload: []byte(`{}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}, nil
		})
		if err != nil {
			t.Fatal(step, err)
		}
		op, _ := st.GetOperation(ctx, p.OperationID)
		if op.CleanupOperationID.IsZero() || op.Continuation.Available {
			t.Fatal("source can continue after cleanup request")
		}
	}
}

func TestRemovalReusesOnlyMatchingCleanupReceipt(t *testing.T) {
	for _, same := range []bool{false, true} {
		_, st := continuationStores(t)
		ctx := t.Context()
		node, installation := util.New(), util.New()
		seed := hysteria.UninstallState{NodeID: node, InstallationID: installation}
		op := operations.Operation{ID: util.New(), NodeID: node, Kind: "vpn.cleanup", Initiator: util.New()}
		msg := hysteria.NewHysteriaUninstallMessage(op.ID, seed)
		if err := st.StartOperation(ctx, op, "node:"+node.String(), msg); err != nil {
			t.Fatal(err)
		}
		if err := st.RecordCleanupReceipt(ctx, msg.ID, installation); err != nil {
			t.Fatal(err)
		}
		if err := st.Complete(ctx, msg, operations.Result{Status: queue.StatusApplied}); err != nil {
			t.Fatal(err)
		}
		if !same {
			seed.InstallationID = util.New()
		}
		op.ID = util.New()
		op.LockNodeIDs = []util.UUID{node, util.New()}
		msg = hysteria.NewVPNRemovalMessage(op.ID, seed, cascade.Removal{})
		if err := st.StartOperation(ctx, op, "node:"+node.String(), msg); err != nil {
			t.Fatal(err)
		}
		if ok, err := st.CleanupReceipt(ctx, msg.ID, seed.InstallationID); err != nil || ok != same {
			t.Fatalf("receipt match=%v want %v err=%v", ok, same, err)
		}
		if ok, err := st.OperationCleanupObserved(ctx, msg.ID); err != nil || ok != same {
			t.Fatalf("marker skip=%v want %v err=%v", ok, same, err)
		}
		got, err := st.GetOperation(ctx, op.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Attempts[0].Configuration.Requested["remove_registration"] != true {
			t.Fatal("missing removal intent")
		}
	}
}
