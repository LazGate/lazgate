package transport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
)

func installationStep(step string) bool {
	return step == operations.InstallSystem || strings.HasPrefix(step, "hysteria.install.") || strings.HasPrefix(step, "awg.install.") || strings.HasPrefix(step, "masque.install.")
}

func (s *Store) checkpointInstallation(ctx context.Context, tx *sql.Tx, id util.UUID, m queue.Message) error {
	if !installationStep(m.Type) {
		return nil
	}
	var lock string
	if err := s.queryRowTx(ctx, tx, s.bind("select lock_key from server_operations where id=?"), id).Scan(&lock); err != nil {
		return err
	}
	raw, err := json.Marshal(installationCheckpoint{Message: m, LockKey: lock})
	if err != nil {
		return err
	}
	sealed, err := s.seal(raw)
	if err != nil {
		return err
	}
	_, err = s.execTx(ctx, tx, s.bind("update server_operations set draft=? where id=?"), string(sealed), id)
	return err
}

func (s *Store) RetryInstallation(ctx context.Context, id util.UUID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize retry with completion and competing retries.
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set state=state where id=?"), id); err != nil {
		return err
	}
	var raw, kind, state string
	var nodeID util.UUID
	if err = s.queryRowTx(ctx, tx, s.bind("select draft,kind,state,node_id from server_operations where id=?"), id).Scan(&raw, &kind, &state, &nodeID); err != nil {
		return err
	}
	if !strings.HasSuffix(kind, ".install") || (state != "failed" && state != "expired" && state != "cancelled") {
		return errors.New("installation cannot be retried in its current state")
	}
	if raw == "" {
		return errors.New("legacy bootstrap has no saved credentials; start a new checked installation only after inspecting its resources")
	}
	plain, err := s.box.Decrypt([]byte(raw))
	if err != nil {
		return err
	}
	var checkpoint installationCheckpoint
	if err = json.Unmarshal(plain, &checkpoint); err != nil {
		return err
	}
	if !checkpoint.CleanupOperationID.IsZero() {
		return errors.New("installation cleanup was requested; this checkpoint cannot be resumed; start a new installation")
	}
	m := checkpoint.Message
	if !installationStep(m.Type) || checkpoint.LockKey == "" {
		return errors.New("installation recovery state is unavailable")
	}
	m.ID = util.New()
	m.Status = queue.StatusPending
	m.ExpirationBase = time.Now()
	m.AvailableAt = time.Now()
	m.Deadline = time.Time{}
	m.Error = ""
	m.ResultPayload = nil
	if m.Type == operations.InstallSystem {
		var state operations.InstallSystemState
		if err = json.Unmarshal(m.Payload, &state); err != nil {
			return err
		}
		state.Retry = true
		m.Payload, _ = json.Marshal(state)
	}
	if m.Type == "awg.install.poll" {
		m.Type = "awg.install.launch"
	}
	// AWG's older payload has a second internal deadline.
	if strings.HasPrefix(m.Type, "awg.install.") && !strings.HasSuffix(m.Type, ".bootstrap") {
		var p map[string]json.RawMessage
		if err = json.Unmarshal(m.Payload, &p); err != nil {
			return err
		}
		var state map[string]json.RawMessage
		if err = json.Unmarshal(p["state"], &state); err != nil {
			return err
		}
		state["runs"], _ = json.Marshal(0)
		state["deadline"], _ = json.Marshal(time.Now().Add(operations.AWGOperationLifetime))
		p["state"], _ = json.Marshal(state)
		m.Payload, _ = json.Marshal(p)
	}
	var envelope map[string]json.RawMessage
	if err = json.Unmarshal(m.Payload, &envelope); err != nil {
		return err
	}
	envelope["retry_id"], _ = json.Marshal(util.New())
	// Recovery must probe facts again after potentially long downtime.
	delete(envelope, "snapshot")
	m.Payload, _ = json.Marshal(envelope)
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set state='running',finished_at_ms=null,lock_key=?,current_step=?,current_message_id=?,cancel_requested=0,wait_reason='',retry_at_ms=0 where id=?"), checkpoint.LockKey, m.Type, m.ID, id); err != nil {
		return operations.ErrOperationBusy
	}
	if err = s.reserveOperationNodes(ctx, tx, operations.Operation{ID: id, NodeID: nodeID}); err != nil {
		return err
	}
	if err = s.checkpointInstallation(ctx, tx, id, m); err != nil {
		return err
	}
	if err = s.enqueueOutboxTx(ctx, tx, m); err != nil {
		return err
	}
	if err = s.operationChanged(ctx, tx, id); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}

func (s *Store) CancelInstallation(ctx context.Context, id util.UUID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Lock in the same order as Complete: queue message, then operation. Never
	// steal an in-flight lease; its worker will observe the cancellation flag.
	if _, err = s.execTx(ctx, tx, s.bind("update transport_outbox_messages set status=status where actor_id=? and id=(select current_message_id from server_operations where id=?)"), queue.ServerActorID, id); err != nil {
		return err
	}
	result, err := s.execTx(ctx, tx, s.bind("update server_operations set cancel_requested=1 where id=? and kind like '%.install' and lock_key is not null and state in ('running','waiting')"), id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("installation is not active")
	}
	if _, err = s.execTx(ctx, tx, s.bind("update transport_outbox_messages set available_at_ms=? where actor_id=? and status='pending' and id=(select current_message_id from server_operations where id=?)"), time.Now().UnixMilli(), queue.ServerActorID, id); err != nil {
		return err
	}
	if err = s.operationChanged(ctx, tx, id); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}

func (s *Store) InstallationCancelled(ctx context.Context, m util.UUID) (bool, error) {
	var flag int
	err := s.queryRow(ctx, s.bind("select cancel_requested from server_operations where current_message_id=?"), m).Scan(&flag)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return flag != 0, err
}
