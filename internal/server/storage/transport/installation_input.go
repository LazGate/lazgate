package transport

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"strings"
)

func (s *Store) InstallationInput(ctx context.Context, id util.UUID) (operations.Operation, queue.Message, error) {
	op, err := s.GetOperation(ctx, id)
	if err != nil {
		return op, queue.Message{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return op, queue.Message{}, err
	}
	defer tx.Rollback()
	m, _, err := s.continuationCheckpoint(ctx, tx, op)
	return op, m, err
}
func (s *Store) EditInstallationInput(ctx context.Context, id, attempt util.UUID, edit func(string, queue.Message) (queue.Message, error)) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := s.execTx(ctx, tx, s.bind(`update server_operations set state=state where id=? and state in ('failed','expired','cancelled') and kind in ('hysteria2.install','amneziawg.install','masque.install','shoes.install','shoes.reinstall','hysteria2.reinstall','amneziawg.reinstall','masque.reinstall')`), id)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return errors.New("installation must be stopped before editing")
	}
	var op operations.Operation
	op.ID = id
	if err = s.queryRowTx(ctx, tx, s.bind(`select o.kind,c.attempt_id,o.current_step from server_operations o join server_operation_checkpoints c on c.operation_id=o.id where o.id=? and c.version=1`), id).Scan(&op.Kind, &op.AttemptID, &op.CurrentStep); err != nil {
		return err
	}
	if attempt != op.AttemptID {
		return errors.New("installation attempt changed; reload settings")
	}
	m, _, err := s.continuationCheckpoint(ctx, tx, op)
	if err != nil {
		return err
	}
	updated, err := edit(op.Kind, m)
	if err != nil {
		return err
	}
	if updated.ID != m.ID || updated.Type != m.Type {
		return errors.New("editing cannot change execution stage")
	}
	raw, err := json.Marshal(updated)
	if err != nil {
		return err
	}
	sealed, err := s.seal(raw)
	if err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind(`update server_operation_checkpoints set payload=? where operation_id=?`), string(sealed), id); err != nil {
		return err
	}
	// The installation draft also feeds a later explicit clean-and-reinstall.
	var draft string
	if err = s.queryRowTx(ctx, tx, s.bind("select draft from server_operations where id=?"), id).Scan(&draft); err != nil {
		return err
	}
	plain, err := s.box.Decrypt([]byte(draft))
	if err != nil {
		return err
	}
	var saved installationCheckpoint
	if err = json.Unmarshal(plain, &saved); err != nil {
		return err
	}
	if !saved.CleanupOperationID.IsZero() {
		return errors.New("cleanup has already been requested")
	}
	saved.Message = updated
	if strings.HasPrefix(updated.Type, "reinstall.") {
		var p operations.Reinstallation
		if err = json.Unmarshal(updated.Payload, &p); err != nil {
			return err
		}
		saved.Message = p.Inner
	}
	if strings.HasSuffix(saved.Message.Type, ".bootstrap") {
		var job operations.BootstrapJob
		if err = json.Unmarshal(saved.Message.Payload, &job); err != nil {
			return err
		}
		snapshot, err := json.Marshal(job.Snapshot)
		if err != nil {
			return err
		}
		if _, err = s.execTx(ctx, tx, s.bind("update server_operations set snapshot=? where id=?"), string(snapshot), id); err != nil {
			return err
		}
	}
	raw, err = json.Marshal(saved)
	if err != nil {
		return err
	}
	sealed, err = s.seal(raw)
	if err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set draft=? where id=?"), string(sealed), id); err != nil {
		return err
	}
	return tx.Commit()
}
