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
	for _, node := range nodes {
		if node.IsZero() {
			continue
		}
		if _, err = s.execTx(ctx, tx, s.bind("insert into server_operation_related_nodes(operation_id,node_id) values(?,?) on conflict do nothing"), operation, node); err != nil {
			return err
		}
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
		if op.Kind == "vpn.cleanup" {
			// Cleanup may run underneath a terminal release reservation. Keep that
			// reservation: no other configuration action may resume a partial release.
			var blocked, others int
			if err := s.queryRowTx(ctx, tx, s.bind("select count(*) from server_operation_resources r join server_operations o on o.id=r.operation_id where r.node_id=? and o.kind='release.vps' and o.state='failed' and o.lock_key is not null"), id).Scan(&blocked); err != nil {
				return err
			}
			if blocked > 0 {
				if err := s.queryRowTx(ctx, tx, s.bind("select count(*) from server_operations where node_id=? and id<>? and lock_key is not null and not (kind='release.vps' and state='failed')"), id, op.ID).Scan(&others); err != nil {
					return err
				}
				if others > 0 {
					return operations.ErrOperationBusy
				}
				continue
			}
		}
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

// A successful cleanup is durable evidence for its node. Keep the whole-host
// reservation until every reserved node has completed cleanup after the failure.
func (s *Store) releaseCleanedUpdateReservations(ctx context.Context, tx *sql.Tx, cleanup util.UUID) error {
	// Serialize completions of different nodes on the same release in PostgreSQL.
	if _, err := s.execTx(ctx, tx, s.bind(`update server_operations set state=state where kind='release.vps' and state='failed' and lock_key is not null and id in
 (select r.operation_id from server_operation_resources r join server_operations c on c.node_id=r.node_id where c.id=? and c.kind='vpn.cleanup' and c.state='done')`), cleanup); err != nil {
		return err
	}

	if _, err := s.execTx(ctx, tx, s.bind(`update server_operation_resources set cleaned_at_ms=? where node_id in
 (select node_id from server_operations where id=? and kind='vpn.cleanup' and state='done' and lock_key is null)
 and operation_id in (select o.id from server_operations o join server_operations c on c.id=?
 where o.kind='release.vps' and o.state='failed' and o.lock_key is not null and c.started_at_ms>=o.finished_at_ms)`), nowMS(), cleanup, cleanup); err != nil {
		return err
	}
	rows, err := s.queryTx(ctx, tx, s.bind(`select o.id from server_operations o
 join server_operation_resources r on r.operation_id=o.id
 join server_operations c on c.node_id=r.node_id
 where c.id=? and c.kind='vpn.cleanup' and c.state='done'
 and o.kind='release.vps' and o.state='failed' and o.lock_key is not null
 and not exists (select 1 from server_operation_resources pending where pending.operation_id=o.id and pending.cleaned_at_ms=0)`), cleanup)
	if err != nil {
		return err
	}
	var ids []util.UUID
	for rows.Next() {
		var id util.UUID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, id := range ids {
		if _, err = s.execTx(ctx, tx, s.bind("update server_operations set lock_key=null where id=? and state='failed'"), id); err != nil {
			return err
		}
		if _, err = s.execTx(ctx, tx, s.bind("delete from server_operation_resources where operation_id=?"), id); err != nil {
			return err
		}
		if err = s.operationChanged(ctx, tx, id); err != nil {
			return err
		}
	}
	return nil
}
