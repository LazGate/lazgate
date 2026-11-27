package transport

import (
	"context"
	"database/sql"
	"sort"

	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
)

// ReserveOperationNodes expands an active operation's reservation atomically.
// A conflict rolls back the whole expansion, retaining only prior reservations.
func (s *Store) ReserveOperationNodes(ctx context.Context, operation util.UUID, nodes []util.UUID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := s.execTx(ctx, tx, s.bind(`update server_operations set state=state where id=? and lock_key is not null`), operation)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count != 1 {
		return operations.ErrOperationBusy
	}
	if err = s.reserveOperationNodes(ctx, tx, operations.Operation{ID: operation, LockNodeIDs: nodes}); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) reserveOperationNodes(ctx context.Context, tx *sql.Tx, op operations.Operation) error {
	// Retain membership while an operation is active, including a failed rollback.
	if _, err := s.execTx(ctx, tx, `delete from server_operation_resources where operation_id in (select id from server_operations where lock_key is null)`); err != nil {
		return err
	}
	ids := append([]util.UUID{op.NodeID}, op.LockNodeIDs...)
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	seen := make(map[util.UUID]bool)
	for _, id := range ids {
		if id.IsZero() || seen[id] {
			continue
		}
		seen[id] = true
		var busy int
		if err := s.queryRowTx(ctx, tx, s.bind(`select count(*) from server_operations where node_id=? and id<>? and lock_key is not null and kind<>'agent.settings'`), id, op.ID).Scan(&busy); err != nil {
			return err
		}
		if busy != 0 {
			return operations.ErrOperationBusy
		}
		result, err := s.execTx(ctx, tx, s.bind(`insert into server_operation_resources(node_id,operation_id) values(?,?) on conflict(node_id) do update set operation_id=excluded.operation_id where server_operation_resources.operation_id=excluded.operation_id`), id, op.ID)
		if err != nil {
			return err
		}
		n, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if n == 0 {
			return operations.ErrOperationBusy
		}
	}
	return nil
}
