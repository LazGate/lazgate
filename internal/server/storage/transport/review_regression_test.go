package transport

import (
	"context"
	"encoding/json"
	"laz/internal/common/digest"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	"strings"
	"testing"
	"time"
)

func TestUncertainMarkerDispatchKeepsPinnedBaselineAcrossContinuation(t *testing.T) {
	ctx := context.Background()
	raw, st := continuationStores(t)
	op, _ := stoppedContinuation(t, st, util.New(), "host:marker")
	if err := st.ContinueOperation(ctx, op.ID, op.Initiator, op.AttemptID); err != nil {
		t.Fatal(err)
	}
	var message util.UUID
	raw.DB().QueryRow("select current_message_id from server_operations where id=?", op.ID).Scan(&message)
	baseline := digest.Sum256([]byte("first"))
	if err := st.SaveMarkerBaseline(ctx, message, "192.0.2.1:22", baseline); err != nil {
		t.Fatal(err)
	}
	if err := st.StartMarkerClaim(ctx, message); err != nil {
		t.Fatal(err)
	}
	meta, err := st.MarkerOperation(ctx, message)
	if err != nil || !meta.CanClaim || !meta.RecoveringClaim || meta.Baselines["192.0.2.1:22"] != baseline {
		t.Fatal(meta, err)
	}
	if err = st.SaveMarkerBaseline(ctx, message, "192.0.2.1:22", digest.Sum256([]byte("second"))); err == nil {
		t.Fatal("replaced pinned baseline")
	}
	if err = st.ConfirmMarkerClaim(ctx, message); err != nil {
		t.Fatal(err)
	}
	meta, err = st.MarkerOperation(ctx, message)
	if err != nil || meta.CanClaim {
		t.Fatal(meta, err)
	}
}
func TestStoppedCascadeReinstallationCanRestartAgain(t *testing.T) {
	for _, state := range []string{"failed", "expired", "cancelled"} {
		t.Run(state, func(t *testing.T) {
			ctx := context.Background()
			raw, st := continuationStores(t)
			p := operations.CascadeUpdate{OperationID: util.New(), NodeID: util.New(), DeadlineMS: time.Now().Add(time.Hour).UnixMilli()}
			m := p.Message(operations.CascadeTunnel)
			if err := st.StartOperation(ctx, operations.Operation{Initiator: util.New(), ID: p.OperationID, NodeID: p.NodeID, Kind: "cascade.reinstall"}, "node:"+p.NodeID.String(), m); err != nil {
				t.Fatal(err)
			}
			if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true}); err != nil {
				t.Fatal(err)
			}
			raw.DB().Exec("update server_operations set state=? where id=?", state, p.OperationID)
			op, err := st.GetOperation(ctx, p.OperationID)
			if err != nil || !op.Reinstallation.Available {
				t.Fatal(op, err)
			}
			if err = st.StartCascadeReinstallation(ctx, p.OperationID, util.New(), util.New()); err != nil {
				t.Fatal(err)
			}
		})
	}
}
func TestCascadeEditsUpdatePreparedNameAndRouting(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	p := operations.CascadeUpdate{OperationID: util.New(), NodeID: util.New(), Name: "before", DeadlineMS: time.Now().Add(time.Hour).UnixMilli(), UpdateTunnel: true, UpdateRouting: false, Plan: domain.Plan{Membership: domain.Membership{Name: "before"}}}
	m := p.Message(operations.CascadeTunnelVerify)
	if err := st.StartOperation(ctx, operations.Operation{Initiator: util.New(), ID: p.OperationID, NodeID: p.NodeID, Kind: "cascade.update"}, "node:"+p.NodeID.String(), m); err != nil {
		t.Fatal(err)
	}
	st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true})
	op, _ := st.GetOperation(ctx, p.OperationID)
	candidate := p
	candidate.Name = "after"
	candidate.Plan.Membership.Policy.Default = domain.Tunnel
	if err := st.EditCascadeInput(ctx, op.ID, op.AttemptID, candidate); err != nil {
		t.Fatal(err)
	}
	_, saved, err := st.InstallationInput(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	var edited operations.CascadeUpdate
	json.Unmarshal(saved.Payload, &edited)
	if edited.Plan.Membership.Name != "after" || !edited.UpdateRouting {
		t.Fatal(edited)
	}
}
func TestSettingsEditRefreshesRelatedPlanWithoutReplacingRollback(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	id, node := util.New(), util.New()
	before := &model.Hysteria2NodeConfig{EndpointPort: 443}
	p := operations.SettingsUpdate{OperationID: id, NodeID: node, Hysteria: before, PreviousHysteria: before, Related: []operations.CascadeUpdate{{Snapshot: []byte("original"), Plan: domain.Plan{Link: domain.Link{ExitNodeID: node}}, ExitHysteria: before}}}
	m := p.Message(operations.SettingsApply)
	if err := st.StartOperation(ctx, operations.Operation{Initiator: util.New(), ID: id, NodeID: node, Kind: "hysteria2.update"}, "node:"+node.String(), m); err != nil {
		t.Fatal(err)
	}
	st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true})
	op, _ := st.GetOperation(ctx, id)
	candidate := p
	candidate.Hysteria = &model.Hysteria2NodeConfig{EndpointPort: 8443}
	if err := st.EditSettingsInput(ctx, id, op.AttemptID, candidate); err != nil {
		t.Fatal(err)
	}
	_, saved, err := st.InstallationInput(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	var edited operations.SettingsUpdate
	json.Unmarshal(saved.Payload, &edited)
	if !edited.RefreshRelated || edited.Related[0].ExitHysteria.EndpointPort != 8443 || string(edited.Related[0].Snapshot) != "original" || edited.PreviousHysteria.EndpointPort != 443 {
		t.Fatal(edited)
	}
}
func TestEditUnregisteredReinstallationCheckpoint(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	inner := queue.Message{ID: util.New(), Type: "hysteria.install.certificate", Payload: []byte(`{"state":{"installation_id":"` + util.New().String() + `","input":{"node_name":"before"}}}`)}
	p := operations.Reinstallation{OperationID: util.New(), NodeID: util.New(), Kind: "hysteria2.install", Inner: inner, ReplacementID: util.New()}
	m := p.Message(operations.ReinstallPrefix + inner.Type)
	if err := st.StartOperation(ctx, operations.Operation{Initiator: util.New(), ID: p.OperationID, NodeID: p.NodeID, Kind: "hysteria2.reinstall"}, "node:"+p.NodeID.String(), m); err != nil {
		t.Fatal(err)
	}
	st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true})
	op, _ := st.GetOperation(ctx, p.OperationID)
	err := st.EditInstallationInput(ctx, op.ID, op.AttemptID, func(_ string, m queue.Message) (queue.Message, error) {
		return operations.EditInstallationInput(m, func(json.RawMessage, *provisioning.SSHConfig) (json.RawMessage, error) {
			return []byte(`{"node_name":"after"}`), nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
	_, saved, err := st.InstallationInput(ctx, op.ID)
	input, _, readErr := operations.InstallationInput(saved)
	if err != nil || readErr != nil || !strings.Contains(string(input), "after") {
		t.Fatal(string(saved.Payload), err)
	}
}

func TestReinstallationExpiryKeepsHostReservation(t *testing.T) {
	for _, kind := range []string{"hysteria2.reinstall", "amneziawg.reinstall", "masque.reinstall", "cascade.reinstall"} {
		t.Run(kind, func(t *testing.T) {
			ctx := context.Background()
			raw, st := continuationStores(t)
			op := operations.Operation{ID: util.New(), NodeID: util.New(), Initiator: util.New(), Kind: kind}
			step := operations.ReinstallCleanup
			if kind == "cascade.reinstall" {
				step = operations.CascadeTunnel
			}
			m := queue.Message{ID: util.New(), ActorID: queue.ServerActorID, Type: step, Payload: []byte(`{}`), Status: queue.StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now()}
			if err := st.StartOperation(ctx, op, "host:expired", m); err != nil {
				t.Fatal(err)
			}
			expired := time.Now().Add(-operations.ExpirationPolicy().Lifetime(step) - time.Minute).UnixMilli()
			if _, err := raw.DB().Exec("update transport_outbox_messages set expiration_base_ms=? where id=?", expired, m.ID.Bytes()); err != nil {
				t.Fatal(err)
			}
			if err := st.CleanupOperations(ctx, 0); err != nil {
				t.Fatal(err)
			}
			var state, lock string
			if err := raw.DB().QueryRow("select state,lock_key from server_operations where id=?", op.ID.Bytes()).Scan(&state, &lock); err != nil {
				t.Fatal(err)
			}
			if state != "failed" || lock != "host:expired" {
				t.Fatal(state, lock)
			}
		})
	}
}

func TestRotationRejectsNameAndPolicyEdits(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	p := operations.CascadeUpdate{OperationID: util.New(), NodeID: util.New(), Name: "before", Rotate: true, DeadlineMS: time.Now().Add(time.Hour).UnixMilli()}
	m := p.Message(operations.CascadePrepare)
	if err := st.StartOperation(ctx, operations.Operation{Initiator: util.New(), ID: p.OperationID, NodeID: p.NodeID, Kind: "cascade.update"}, "node:"+p.NodeID.String(), m); err != nil {
		t.Fatal(err)
	}
	if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true}); err != nil {
		t.Fatal(err)
	}
	op, _ := st.GetOperation(ctx, p.OperationID)
	for _, field := range []string{"name", "policy", "exit"} {
		candidate := p
		if field == "name" {
			candidate.Name = "after"
		} else if field == "exit" {
			candidate.Plan.Link.ExitNodeID = util.New()
		} else {
			candidate.Plan.Membership.Policy.Default = domain.Direct
		}
		if err := st.EditCascadeInput(ctx, op.ID, op.AttemptID, candidate); err == nil {
			t.Fatal("rotation accepted", field)
		}
	}
}

func TestDNSSettingsEditRepreparesNetworkAndPreservesRollback(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	before := &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6Auto}
	p := operations.SettingsUpdate{OperationID: util.New(), NodeID: util.New(), Network: before, PreviousHysteria: &model.Hysteria2NodeConfig{EndpointPort: 443}, Hysteria: &model.Hysteria2NodeConfig{EndpointPort: 443}}
	m := p.Message(operations.SettingsDNS)
	if err := st.StartOperation(ctx, operations.Operation{Initiator: util.New(), ID: p.OperationID, NodeID: p.NodeID, Kind: "hysteria2.update"}, "node:"+p.NodeID.String(), m); err != nil {
		t.Fatal(err)
	}
	if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true}); err != nil {
		t.Fatal(err)
	}
	op, _ := st.GetOperation(ctx, p.OperationID)
	candidate := p
	candidate.Network = &provisioning.NetworkSettings{}
	if err := st.EditSettingsInput(ctx, op.ID, op.AttemptID, candidate); err != nil {
		t.Fatal(err)
	}
	_, saved, err := st.InstallationInput(ctx, op.ID)
	if err != nil {
		t.Fatal(err)
	}
	var got operations.SettingsUpdate
	json.Unmarshal(saved.Payload, &got)
	if !got.RefreshNetwork || !got.RefreshRelated || got.Network.OutgoingIPv6 == before.OutgoingIPv6 || got.PreviousHysteria.EndpointPort != 443 {
		t.Fatalf("%+v", got)
	}
}

func TestRepeatedCascadeReinstallationKeepsOriginalUpdate(t *testing.T) {
	ctx := context.Background()
	_, st := continuationStores(t)
	original := util.New()
	p := operations.CascadeUpdate{OperationID: util.New(), NodeID: util.New(), ReplacesKind: "cascade.update", ReplacesOperationID: original, DeadlineMS: time.Now().Add(time.Hour).UnixMilli()}
	m := p.Message(operations.CascadeApply)
	if err := st.StartOperation(ctx, operations.Operation{Initiator: util.New(), ID: p.OperationID, NodeID: p.NodeID, Kind: "cascade.reinstall"}, "node:"+p.NodeID.String(), m); err != nil {
		t.Fatal(err)
	}
	if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true}); err != nil {
		t.Fatal(err)
	}
	next := util.New()
	if err := st.StartCascadeReinstallation(ctx, p.OperationID, next, util.New()); err != nil {
		t.Fatal(err)
	}
	op, err := st.GetOperation(ctx, next)
	if err != nil {
		t.Fatal(err)
	}
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	saved, _, err := st.continuationCheckpoint(ctx, tx, op)
	if err != nil {
		t.Fatal(err)
	}
	var got operations.CascadeUpdate
	json.Unmarshal(saved.Payload, &got)
	if len(got.ReplacedUpdates) != 1 || got.ReplacedUpdates[0] != original || got.ReplacesOperationID != p.OperationID {
		t.Fatal("lost original update lineage")
	}
}

func TestAddressEditUpdatesCheckpointAndDraftBeforeUnfinishedNetwork(t *testing.T) {
	for _, step := range []string{operations.SettingsNetwork, operations.SettingsDNS, operations.SettingsDNSWait} {
		ctx := context.Background()
		_, st := continuationStores(t)
		p := operations.SettingsUpdate{OperationID: util.New(), NodeID: util.New(), Hysteria: &model.Hysteria2NodeConfig{EndpointPort: 443}, PreviousHysteria: &model.Hysteria2NodeConfig{EndpointPort: 8443}, Network: &provisioning.NetworkSettings{DDNS: &ddns.Installation{IPMode: "v4", IPv4: "8.8.8.8"}}, AddressChange: &operations.AddressChange{Endpoint: "vpn.example", IPMode: "v4", IPv4: "8.8.8.8", Resolved: &ddns.Installation{IPv4: "8.8.8.8"}}, ResolvedDDNS: &ddns.Installation{IPv4: "8.8.8.8"}}
		m := p.Message(step)
		if err := st.StartOperation(ctx, operations.Operation{ID: p.OperationID, NodeID: p.NodeID, Initiator: util.New(), Kind: "hysteria2.addresses.update"}, "node:"+p.NodeID.String(), m); err != nil {
			t.Fatal(err)
		}
		if err := st.Complete(ctx, m, operations.Result{Status: queue.StatusFailed, KeepOperationLock: true}); err != nil {
			t.Fatal(err)
		}
		op, _ := st.GetOperation(ctx, p.OperationID)
		candidate := p
		change := *p.AddressChange
		change.IPv4 = "1.1.1.1"
		candidate.AddressChange = &change
		err := st.EditSettingsInput(ctx, op.ID, op.AttemptID, candidate)
		if step == operations.SettingsDNSWait {
			if err == nil {
				t.Fatal("changed addresses after DNS")
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		_, saved, err := st.InstallationInput(ctx, op.ID)
		if err != nil {
			t.Fatal(err)
		}
		var got operations.SettingsUpdate
		json.Unmarshal(saved.Payload, &got)
		if got.AddressChange.IPv4 != "1.1.1.1" || got.AddressChange.Resolved != nil || got.ResolvedDDNS != nil || got.Network.DDNS.IPv4 != "1.1.1.1" || got.PreviousHysteria.EndpointPort != 8443 || step == operations.SettingsDNS && !got.RefreshNetwork {
			t.Fatal("stale checkpoint or lost rollback")
		}
		draft, err := st.OperationDraft(ctx, op.ID)
		if err != nil || draft.AddressChange.IPv4 != "1.1.1.1" || draft.AddressChange.Resolved != nil {
			t.Fatal("stale draft", err)
		}
		if err = st.EditSettingsInput(ctx, op.ID, util.New(), candidate); err == nil {
			t.Fatal("stale attempt accepted")
		}
	}
}
