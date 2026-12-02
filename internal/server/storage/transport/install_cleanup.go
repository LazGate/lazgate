package transport

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
)

// StartInstallationCleanup serializes with retry/cancellation and reserves both
// the original host and node before enqueueing the encrypted cleanup payload.
func (s *Store) StartInstallationCleanup(ctx context.Context, source, id, initiator util.UUID, build operations.InstallationCleanupBuilder) error {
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
	var raw, kind, state, name, heldLock string
	var node util.UUID
	if err = s.queryRowTx(ctx, tx, s.bind("select draft,kind,state,node_id,node_name,coalesce(lock_key,'') from server_operations where id=?"), source).Scan(&raw, &kind, &state, &node, &name, &heldLock); err != nil {
		return err
	}
	if kind != "hysteria2.install" && kind != "amneziawg.install" && kind != "masque.install" {
		return errors.New("not a VPN installation operation")
	}
	if state != "failed" && state != "expired" && state != "cancelled" {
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
	target, first, err := build(kind, checkpoint.Message)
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
	if err = s.startOperationTx(ctx, tx, op, checkpoint.LockKey, first); err != nil {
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
