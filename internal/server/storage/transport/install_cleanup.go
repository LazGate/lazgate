package transport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"strings"
)

// StartInstallationCleanup serializes with retry/cancellation and reserves both
// the original host and node before enqueueing the encrypted cleanup payload.
func (s *Store) StartInstallationCleanup(ctx context.Context, source, id, initiator util.UUID, build operations.InstallationCleanupBuilder) error {
	return s.startInstallationCleanup(ctx, source, id, initiator, build, false)
}
func (s *Store) StartReinstallation(ctx context.Context, source, id, initiator util.UUID, build operations.InstallationCleanupBuilder) error {
	return s.startInstallationCleanup(ctx, source, id, initiator, build, true)
}
func (s *Store) startInstallationCleanup(ctx context.Context, source, id, initiator util.UUID, build operations.InstallationCleanupBuilder, reinstall bool) error {
	if s.box == nil {
		return errors.New("installation cleanup requires transport encryption")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set state=state where id=?"), source); err != nil {
		return err
	}
	var raw, kind, state, name, heldLock, step string
	var restart *operations.Reinstallation
	var node util.UUID
	if err = s.queryRowTx(ctx, tx, s.bind("select draft,kind,state,node_id,node_name,coalesce(lock_key,''),current_step from server_operations where id=?"), source).Scan(&raw, &kind, &state, &node, &name, &heldLock, &step); err != nil {
		return err
	}
	if strings.HasSuffix(kind, ".reinstall") && kind != "cascade.reinstall" {
		if state != "done" {
			saved, _, e := s.continuationCheckpoint(ctx, tx, operations.Operation{ID: source, Kind: kind, CurrentStep: step})
			if e != nil {
				return e
			}
			saved, e = operations.MarkerSource(saved)
			if e != nil {
				return e
			}
			restart = &operations.Reinstallation{}
			if e = json.Unmarshal(saved.Payload, restart); e != nil {
				return e
			}
		}
		kind = strings.TrimSuffix(kind, ".reinstall") + ".install"
	}
	if kind != "hysteria2.install" && kind != "amneziawg.install" && kind != "shoes.install" && kind != "masque.install" {
		return errors.New("not a VPN installation operation")
	}
	if state != "failed" && state != "expired" && state != "cancelled" && !(reinstall && state == "done") {
		return errors.New("stop the installation before cleaning its VPS")
	}
	if raw == "" {
		return errors.New("installation has no saved SSH access; inspect the VPS before manual cleanup")
	}
	plain, err := s.box.Decrypt([]byte(raw))
	if err != nil {
		return errors.New("cannot read saved installation access")
	}
	var checkpoint installationCheckpoint
	if err = json.Unmarshal(plain, &checkpoint); err != nil || checkpoint.LockKey == "" {
		return errors.New("invalid saved installation checkpoint")
	}
	if !checkpoint.CleanupOperationID.IsZero() {
		return errors.New("cleanup or reinstallation has already been requested")
	}
	// Reserve the old target before transferring its reservation to cleanup.
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set lock_key=? where id=?"), checkpoint.LockKey, source); err != nil {
		return operations.ErrOperationBusy
	}
	if err = s.reserveOperationNodes(ctx, tx, operations.Operation{ID: source, NodeID: node}); err != nil {
		return err
	}
	saved := checkpoint.Message
	if restart != nil {
		saved = restart.Inner
		if !reinstall {
			saved = restart.Message(operations.ReinstallCleanup)
		}
	}
	target, first, err := build(kind, saved)
	if err != nil {
		return err
	}
	if target.IsZero() || target != node {
		return errors.New("installation checkpoint node mismatch")
	}
	// Expired/uncertain remote stages can retain their reservation. Transfer it
	// atomically to cleanup; a failed enqueue rolls back the release as well.
	if heldLock != "" && heldLock != checkpoint.LockKey {
		return errors.New("installation reservation mismatch")
	}
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set lock_key=null where id=?"), source); err != nil {
		return err
	}
	op := operations.Operation{ID: id, NodeID: node, NodeName: name, Kind: "vpn.cleanup", Initiator: initiator}
	if reinstall {
		op.Kind = strings.TrimSuffix(kind, ".install") + ".reinstall"
		var p operations.Reinstallation
		if err = json.Unmarshal(first.Payload, &p); err != nil {
			return err
		}
		if restart != nil {
			p.Restart = &operations.ReinstallationRestart{OperationID: source, ReplacementID: restart.ReplacementID, AccessPrepared: step != operations.ReinstallAccess}
			if restart.Restart != nil {
				p.Restart.AccessPrepared = p.Restart.AccessPrepared || restart.Restart.AccessPrepared
				p.Restart.Ancestors = append([]provisioning.ReinstallationOwner{{OperationID: restart.Restart.OperationID, ReplacementID: restart.Restart.ReplacementID}}, restart.Restart.Ancestors...)
			}
			p.Target, p.Access = restart.Target, restart.Access
			first = p.Message(operations.ReinstallAccess)
		}
		op.LockNodeIDs = p.Related
	}
	if err = s.startOperationTx(ctx, tx, op, checkpoint.LockKey, first); err != nil {
		return err
	}
	if err = s.linkConfigurationSource(ctx, tx, source, id); err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind("update server_operation_checkpoints set version=-1 where operation_id=?"), source); err != nil {
		return err
	}
	// Invalidate continuation before any cleanup can execute. A partial cleanup
	// is enough to make this installation checkpoint unusable for provisioning.
	checkpoint.CleanupOperationID = id
	updated, err := json.Marshal(checkpoint)
	if err != nil {
		return err
	}
	sealed, err := s.seal(updated)
	if err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set draft=? where id=?"), string(sealed), source); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}

func (s *Store) reinstallationCapability(ctx context.Context, tx *sql.Tx, op operations.Operation) operations.ContinuationCapability {
	deny := operations.ContinuationCapability{Reason: "Reinstallation requires a stopped or completed VPN installation with saved access"}
	if (op.Kind == "cascade.update" || op.Kind == "cascade.reinstall") && (op.State == "failed" || op.State == "expired" || op.State == "cancelled" || op.State == "done" || op.State == "restored") {
		m, _, err := s.continuationCheckpoint(ctx, tx, op)
		if err != nil {
			return deny
		}
		m, err = operations.MarkerSource(m)
		if err != nil {
			return deny
		}
		var p operations.CascadeUpdate
		if err = json.Unmarshal(m.Payload, &p); err != nil || p.Detach || p.NodeID.IsZero() {
			return deny
		}
		return operations.ContinuationCapability{Available: true}
	}
	kind := op.Kind
	if strings.HasSuffix(kind, ".reinstall") {
		kind = strings.TrimSuffix(kind, ".reinstall") + ".install"
	}
	if kind != "hysteria2.install" && kind != "amneziawg.install" && kind != "shoes.install" && kind != "masque.install" {
		return deny
	}
	if op.State != "failed" && op.State != "expired" && op.State != "cancelled" && op.State != "done" {
		return deny
	}
	if !op.CleanupOperationID.IsZero() {
		return deny
	}
	var raw string
	if err := s.queryRowTx(ctx, tx, s.bind("select draft from server_operations where id=?"), op.ID).Scan(&raw); err != nil || raw == "" {
		return deny
	}
	return operations.ContinuationCapability{Available: true}
}
