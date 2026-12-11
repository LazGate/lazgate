package transport

import (
	"context"
	"encoding/json"
	"errors"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
)

type installationCheckpoint struct {
	CleanupOperationID util.UUID     `json:"cleanup_operation_id,omitempty"`
	Message            queue.Message `json:"message"`
	LockKey            string        `json:"lock_key"`
}

func (s *Store) QueueBootstrap(ctx context.Context, id, nodeID util.UUID, m queue.Message) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var lock string
	if err = s.queryRowTx(ctx, tx, s.bind("select lock_key from server_operations where id=? and current_step='install.bootstrap' and state='running'"), id).Scan(&lock); err != nil {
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
	var job operations.BootstrapJob
	if err = json.Unmarshal(m.Payload, &job); err != nil {
		return err
	}
	snapshot, err := json.Marshal(job.Snapshot)
	if err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind("update server_operations set snapshot=? where id=?"), string(snapshot), id); err != nil {
		return err
	}
	if err = s.enqueueOutboxTx(ctx, tx, m); err != nil {
		return err
	}
	if err = s.reserveOperationNodes(ctx, tx, operations.Operation{ID: id, NodeID: nodeID}); err != nil {
		return err
	}
	result, err := s.execTx(ctx, tx, s.bind("update server_operations set node_id=?,current_step=?,current_message_id=?,draft=? where id=? and current_step='install.bootstrap'"), nodeID, m.Type, m.ID, string(sealed), id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return errors.New("bootstrap already queued")
	}
	if err = s.saveContinuationCheckpoint(ctx, tx, id, m); err != nil {
		return err
	}
	if err := s.recordConfiguration(ctx, tx, id, m); err != nil {
		return err
	}
	if err = s.operationChanged(ctx, tx, id); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}
