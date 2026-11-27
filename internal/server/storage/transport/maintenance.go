package transport

import (
	"context"
	"encoding/json"
	"laz/internal/common/queue"
	"laz/internal/common/util"
)

// Cancellation is terminal: a late acknowledgement cannot enqueue another step.
func (s *Store) CancelNodeCommands(ctx context.Context, nodeID util.UUID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := s.queryTx(ctx, tx, s.bind(`select id,payload from transport_outbox_messages where actor_id=? and status in ('pending','in_flight')`), queue.ServerActorID)
	if err != nil {
		return err
	}
	var ids []util.UUID
	for rows.Next() {
		var id util.UUID
		var raw []byte
		if err = rows.Scan(&id, &raw); err != nil {
			rows.Close()
			return err
		}
		if s.box != nil {
			raw, err = s.box.Decrypt(raw)
			if err != nil {
				rows.Close()
				return err
			}
		}
		var p struct {
			NodeID util.UUID `json:"node_id"`
			Node   util.UUID `json:"NodeID"`
		}
		if json.Unmarshal(raw, &p) == nil && (p.NodeID == nodeID || p.Node == nodeID) {
			ids = append(ids, id)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	const reason = "На обслуживании: выполнение на сервере пропущено"
	for _, id := range ids {
		if _, err = s.execTx(ctx, tx, s.bind(`update transport_outbox_messages set status='applied',error='',terminal_at_ms=? where actor_id=? and id=?`), nowMS(), queue.ServerActorID, id); err != nil {
			return err
		}
	}
	if _, err = s.execTx(ctx, tx, s.bind(`insert into server_operation_results(message_id,operation_id,step,state,reason,completed_at_ms) select current_message_id,id,current_step,'applied',?,? from server_operations where node_id=? and lock_key is not null on conflict(message_id) do nothing`), reason, nowMS(), nodeID); err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind(`update server_operations set state='done',finished_at_ms=?,lock_key=null where node_id=? and lock_key is not null`), nowMS(), nodeID); err != nil {
		return err
	}
	if err = s.operationChanged(ctx, tx, util.UUID{}); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}
