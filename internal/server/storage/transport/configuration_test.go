package transport

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

func TestConfigurationHistory(t *testing.T) {
	for _, backend := range []string{"sqlite", "postgres"} {
		t.Run(backend, func(t *testing.T) {
			var st *Store
			if backend == "postgres" {
				st = postgresOperationStore(t)
			} else {
				_, st = continuationStores(t)
			}
			testAttemptHistory(t, st)
			testConfigurationRetention(t, st)
		})
	}
}
func testAttemptHistory(t *testing.T, st *Store) {
	ctx := t.Context()
	op := operations.Operation{ID: util.New(), NodeID: util.New(), Initiator: util.New(), Kind: "hysteria2.install", NodeName: "original"}
	seed := func(address string) map[string]any {
		return map[string]any{"input": map[string]any{"node_name": "original", "ssh_host": "192.0.2.1", "ssh_port": 22, "hysteria_port": 8443, "ddns": map[string]any{"ipv4": address, "ip_mode": "v4"}, "settings": map[string]any{"disableUDP": false, "blocked_countries": []string{}, "obfs": map[string]string{"password": "secret-canary"}, "outbounds": []any{map[string]string{"password": "secret-canary", "url": "https://host/path/secret-canary", "unknown": "secret-canary"}}}}}
	}
	admission, err := operations.InstallationConfiguration(op.Kind, op.NodeName, seed("auto")["input"])
	if err != nil {
		t.Fatal(err)
	}
	op.AdmissionConfiguration = admission
	if err := st.ReserveBootstrap(ctx, op, "test:"+op.ID.String()); err != nil {
		t.Fatal(err)
	}
	reopened, err := New(st.transport, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	st = reopened
	accepted, err := st.GetOperation(ctx, op.ID)
	if err != nil || len(accepted.Attempts) != 1 || accepted.Attempts[0].Configuration.Requested["endpoint_port"] != float64(8443) {
		t.Fatal("missing admission after restart", err)
	}
	if err := operations.EnqueueBootstrap(ctx, st, op, op.NodeID, "hysteria", seed("auto"), provisioning.SSHConfig{User: "root", Password: "secret-canary"}, false); err != nil {
		t.Fatal(err)
	}
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	first, _, err := st.continuationCheckpoint(ctx, tx, op)
	tx.Rollback()
	if err != nil {
		t.Fatal(err)
	}
	failure := operations.Result{Status: queue.StatusFailed, ConfigurationEvidence: map[string]any{"previous_stage": "confirmed"}}
	if err = st.Complete(ctx, first, failure); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetOperation(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Attempts) != 1 {
		t.Fatalf("attempts=%d", len(got.Attempts))
	}
	original, _ := json.Marshal(got.Attempts[0])
	if strings.Contains(string(original), "secret-canary") || !strings.Contains(string(original), `"blocked_countries":[]`) || !strings.Contains(string(original), `"disableUDP":false`) {
		t.Fatal("unsafe or incomplete snapshot")
	}
	if err = st.EditInstallationInput(ctx, op.ID, got.AttemptID, func(_ string, m queue.Message) (queue.Message, error) {
		var job operations.BootstrapJob
		if e := json.Unmarshal(m.Payload, &job); e != nil {
			return m, e
		}
		job.Seed, _ = json.Marshal(seed("8.8.8.8"))
		m.Payload, _ = json.Marshal(job)
		return m, nil
	}); err != nil {
		t.Fatal(err)
	}
	if err = st.ContinueOperation(ctx, op.ID, op.Initiator, got.AttemptID); err != nil {
		t.Fatal(err)
	}
	if err = st.Complete(ctx, first, failure); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetOperation(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Attempts) != 2 {
		t.Fatalf("attempts=%d", len(got.Attempts))
	}
	old, _ := json.Marshal(got.Attempts[0])
	latest, _ := json.Marshal(got.Attempts[1])
	if got.Attempts[1].ConfirmedBy["previous_stage"] != 1 || string(old) != string(original) || !strings.Contains(string(latest), "8.8.8.8") || !strings.Contains(string(got.Attempts[1].Confirmed), "previous_stage") {
		t.Fatal("retry changed evidence or lost the new input")
	}
	// Finishing the resumed attempt starts a new retention window for both.
	tx, err = st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	next, _, err := st.continuationCheckpoint(ctx, tx, op)
	tx.Rollback()
	if err != nil {
		t.Fatal(err)
	}
	if err = st.Complete(ctx, next, operations.Result{Status: queue.StatusApplied, ConfigurationEvidence: map[string]any{"installed": map[string]any{"port": 8443}}}); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetOperation(ctx, op.ID)
	if err != nil || got.Attempts[1].ConfirmedBy["installed"] != 2 {
		t.Fatal("missing successful result", err)
	}
	if err = st.cleanupOperationsAt(ctx, model.OperationJournalRetention, time.UnixMilli(got.FinishedAtMS).Add(model.OperationJournalRetention-time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	got, err = st.GetOperation(ctx, op.ID)
	if err != nil || len(got.Attempts) != 2 {
		t.Fatal("resumed retention", err)
	}
	var leaks int
	if err = st.queryRow(ctx, "select count(*) from server_operation_configurations where configuration like '%canary%' or confirmed like '%canary%' or effective like '%canary%'").Scan(&leaks); err != nil || leaks != 0 {
		t.Fatal("secret in storage", err)
	}
}

func testConfigurationRetention(t *testing.T, st *Store) {
	ctx := t.Context()
	end := time.Now().Truncate(time.Millisecond)
	active := operations.Operation{ID: util.New(), NodeID: util.New(), Initiator: util.New(), Kind: "release.vps"}
	future := end.Add(model.OperationJournalRetention + time.Hour)
	activeMessage := (operations.ReleaseUpdate{OperationID: active.ID, StartedAt: future}).Message(operations.ReleaseAdmission)
	if err := st.StartOperation(ctx, active, "active:"+active.ID.String(), activeMessage); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"done", "failed", "cancelled", "restored"} {
		p := operations.SettingsUpdate{OperationID: util.New(), NodeID: util.New(), Initiator: util.New(), Hysteria: &model.Hysteria2NodeConfig{EndpointPort: 443}, PreviousHysteria: &model.Hysteria2NodeConfig{EndpointPort: 8443}}
		first := p.Message(operations.SettingsPublish)
		op := operations.Operation{ID: p.OperationID, NodeID: p.NodeID, Kind: "hysteria2.update", Initiator: p.Initiator}
		if err := st.StartOperation(ctx, op, "test:"+op.ID.String(), first); err != nil {
			t.Fatal(err)
		}
		if err := st.Complete(ctx, first, operations.Result{Status: queue.StatusApplied, OperationState: state}); err != nil {
			t.Fatal(err)
		}
		if _, err := st.exec(ctx, st.bind("update server_operations set finished_at_ms=? where id=?"), end.UnixMilli(), op.ID); err != nil {
			t.Fatal(err)
		}
		for _, age := range []time.Duration{31 * 24 * time.Hour, model.OperationJournalRetention - time.Millisecond} {
			if err := st.cleanupOperationsAt(ctx, model.OperationJournalRetention, end.Add(age)); err != nil {
				t.Fatal(err)
			}
			items, err := st.ListOperations(ctx, op.NodeID)
			if err != nil || len(items) != 1 {
				t.Fatal("list retention", err)
			}
			got, err := st.GetOperation(ctx, op.ID)
			if err != nil || len(got.Attempts) != 1 || got.Attempts[0].Configuration == nil {
				t.Fatal("detail retention", err)
			}
		}
		if err := st.cleanupOperationsAt(ctx, model.OperationJournalRetention, end.Add(model.OperationJournalRetention)); err != nil {
			t.Fatal(err)
		}
		if _, err := st.GetOperation(ctx, op.ID); err == nil {
			t.Fatal("expired operation was retained")
		}
	}
	running, err := st.GetOperation(ctx, active.ID)
	if err != nil || running.State != "running" || len(running.Attempts) != 1 || running.Attempts[0].Configuration == nil {
		t.Fatal("active attempt was collected", err)
	}

}

type historyNodeStore struct {
	operations.ConfigurationStore
	node    model.Node
	config  model.Hysteria2NodeConfig
	deleted bool
}

func (s *historyNodeStore) GetNode(id util.UUID) (model.Node, error) {
	if id != s.node.ID || s.deleted {
		return model.Node{}, storageerrors.ErrNotFound
	}
	return s.node, nil
}
func (s *historyNodeStore) GetHysteria2NodeConfig(util.UUID) (model.Hysteria2NodeConfig, error) {
	return s.config, nil
}

func TestConfigurationAfterNodeRemoval(t *testing.T) {
	_, st := continuationStores(t)
	ctx := t.Context()
	nodes := &historyNodeStore{node: model.Node{ID: util.New(), Name: "original", Type: model.NodeTypeNativeHy2}, config: model.Hysteria2NodeConfig{EndpointPort: 8443}}
	st.SetConfigurationStore(nodes)
	before := nodes.config
	nodes.config.EndpointPort = 443
	change := operations.SettingsUpdate{OperationID: util.New(), NodeID: nodes.node.ID, PreviousHysteria: &before, Hysteria: &nodes.config}
	edit := operations.Operation{ID: change.OperationID, NodeID: nodes.node.ID, Initiator: util.New(), Kind: "hysteria2.update", NodeName: nodes.node.Name}
	msg := change.Message(operations.SettingsApply)
	if err := st.StartOperation(ctx, edit, "edit", msg); err != nil {
		t.Fatal(err)
	}
	if err := st.Complete(ctx, msg, operations.Result{Status: queue.StatusApplied, ConfigurationEvidence: map[string]any{"applied": operations.ProtocolConfiguration(change.Hysteria, nil, nil)}}); err != nil {
		t.Fatal(err)
	}
	nodes.node.Name = "renamed"
	cleanup := operations.Operation{ID: util.New(), NodeID: nodes.node.ID, Initiator: edit.Initiator, Kind: "vpn.cleanup", NodeName: nodes.node.Name}
	raw, _ := json.Marshal(map[string]any{"state": map[string]any{"node": nodes.node, "installation_id": util.New(), "ssh_password": "cleanup-canary"}})
	msg = queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: "hysteria.uninstall.cleanup", Payload: raw, AvailableAt: time.Now(), ExpirationBase: time.Now()}
	if err := st.StartOperation(ctx, cleanup, "cleanup", msg); err != nil {
		t.Fatal(err)
	}
	nodes.deleted = true
	nodes.config.EndpointPort = 9999
	got, err := st.GetOperation(ctx, edit.ID)
	if err != nil {
		t.Fatal(err)
	}
	view := got.Attempts[0].Configuration
	if view.Name != "original" || view.Requested["endpoint_port"] != float64(443) || view.Before["endpoint_port"] != float64(8443) {
		t.Fatal(view)
	}
	got, err = st.GetOperation(ctx, cleanup.ID)
	if err != nil {
		t.Fatal(err)
	}
	encoded, _ := json.Marshal(got.Attempts[0].Configuration)
	for _, want := range []string{"renamed", `"endpoint_port":443`, `"remove_registration":false`} {
		if !strings.Contains(string(encoded), want) {
			t.Fatal("missing removal snapshot field", want)
		}
	}
	if strings.Contains(string(encoded), "9999") || strings.Contains(string(encoded), "cleanup-canary") {
		t.Fatal("snapshot depended on current data or contained credentials")
	}
}

func TestContinuationDoesNotBackfillPreviousAttempt(t *testing.T) {
	_, st := continuationStores(t)
	op, _ := stoppedContinuation(t, st, util.New(), "host:legacy")
	if _, err := st.exec(t.Context(), st.bind("delete from server_operation_configurations where attempt_id=?"), op.AttemptID); err != nil {
		t.Fatal(err)
	}
	if err := st.ContinueOperation(t.Context(), op.ID, op.Initiator, op.AttemptID); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetOperation(t.Context(), op.ID)
	if err != nil || len(got.Attempts) != 2 || got.Attempts[0].Configuration != nil || got.Attempts[1].Configuration == nil {
		t.Fatal("unexpected legacy attempt history", err)
	}
}
