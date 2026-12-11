package transport

import (
	"context"
	"laz/internal/common/queue"
	"laz/internal/server/common/model"
)

// Settings delivery is a normal journalled operation, but its lock is scoped to
// this command, so it neither blocks installation nor native VPN operations.
func (s *Store) EnqueueAgentSettings(ctx context.Context, msg queue.Message, p model.PendingAgentSettings) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := s.execTx(ctx, tx, s.bind(`insert into server_operations(id,node_id,node_name,kind,initiator,state,current_step,current_message_id,lock_key,started_at_ms) values(?,?,?,'agent.settings',?,'waiting',?,?,?,?) on conflict(id) do nothing`), msg.ID, p.NodeID, p.NodeName, queue.ServerActorID, msg.Type, msg.ID, "agent.settings/"+msg.ID.String(), nowMS())
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return nil
	}
	if err = s.saveContinuationCheckpoint(ctx, tx, msg.ID, msg); err != nil {
		return err
	}
	if err = s.recordConfiguration(ctx, tx, msg.ID, msg); err != nil {
		return err
	}
	if err = s.enqueueOutboxTx(ctx, tx, msg); err != nil {
		return err
	}
	if err = s.operationChanged(ctx, tx, msg.ID); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}
