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
	return operations.IsInstallPreparation(step) || strings.HasPrefix(step, "hysteria.install.") || strings.HasPrefix(step, "awg.install.") || strings.HasPrefix(step, "shoes.install.") || strings.HasPrefix(step, "masque.install.")
}

func (s *Store) checkpointInstallation(ctx context.Context, tx *sql.Tx, id util.UUID, m queue.Message) error {
	if strings.HasPrefix(m.Type, "reinstall.") {
		var p operations.Reinstallation
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return err
		}
		m = p.Inner
	}
	if !installationStep(m.Type) || len(m.Payload) == 0 {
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
	op, err := s.GetOperation(ctx, id)
	if err != nil {
		return err
	}
	return s.ContinueOperation(ctx, id, op.Initiator, op.AttemptID)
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
	result, err := s.execTx(ctx, tx, s.bind("update server_operations set cancel_requested=1 where id=? and (kind like '%.install' or kind like '%.reinstall') and lock_key is not null and state in ('running','waiting')"), id)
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
