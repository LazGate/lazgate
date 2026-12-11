package transport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"time"
)

func (s *Store) StartCascadeReinstallation(ctx context.Context, source, id, initiator util.UUID) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := s.execTx(ctx, tx, s.bind(`update server_operations set state=state where id=? and kind in ('cascade.update','cascade.reinstall') and state in ('failed','expired','cancelled','done','restored')`), source)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n != 1 {
		return errors.New("cascade operation must be stopped or completed")
	}
	op := operations.Operation{ID: source}
	if err = s.queryRowTx(ctx, tx, s.bind(`select node_id,node_name,kind,current_step from server_operations where id=?`), source).Scan(&op.NodeID, &op.NodeName, &op.Kind, &op.CurrentStep); err != nil {
		return err
	}
	m, lock, err := s.continuationCheckpoint(ctx, tx, op)
	if err != nil {
		return err
	}
	m, err = operations.MarkerSource(m)
	if err != nil {
		return err
	}
	var p operations.CascadeUpdate
	if err = json.Unmarshal(m.Payload, &p); err != nil {
		return err
	}
	if p.NodeID != op.NodeID || p.Detach {
		return errors.New("removed cascade cannot be reinstalled from this checkpoint")
	}
	if _, err = s.execTx(ctx, tx, s.bind(`update server_operations set lock_key=? where id=?`), lock, source); err != nil {
		return operations.ErrOperationBusy
	}
	// Reserve all original participants before transferring the reservation.
	related, err := s.operationRelatedNodes(ctx, tx, source)
	if err != nil {
		return err
	}
	if err = s.reserveOperationNodes(ctx, tx, operations.Operation{ID: source, NodeID: op.NodeID, LockNodeIDs: related}); err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind(`update server_operations set lock_key=null where id=?`), source); err != nil {
		return err
	}
	if op.Kind == "cascade.update" {
		p.ReplacedUpdates = append(p.ReplacedUpdates, source)
	}
	if p.ReplacesKind == "cascade.update" && !p.ReplacesOperationID.IsZero() {
		found := false
		for _, id := range p.ReplacedUpdates {
			found = found || id == p.ReplacesOperationID
		}
		if !found {
			p.ReplacedUpdates = append(p.ReplacedUpdates, p.ReplacesOperationID)
		}
	}
	p.ReplacesOperationID, p.ReplacesKind = source, op.Kind
	p.OperationID = id
	p.Initiator = initiator
	p.Snapshot = nil
	p.Failure = ""
	p.DeadlineMS = time.Now().Add(operations.SettingsStepLifetime).UnixMilli()
	next := operations.Operation{ID: id, NodeID: op.NodeID, NodeName: op.NodeName, Initiator: initiator, Kind: "cascade.reinstall", LockNodeIDs: related}
	if err = s.startOperationTx(ctx, tx, next, lock, p.Message(operations.CascadeReinstallPrepare)); err != nil {
		return err
	}
	if err = s.linkConfigurationSource(ctx, tx, source, id); err != nil {
		return err
	}
	if _, err = s.execTx(ctx, tx, s.bind(`update server_operation_checkpoints set version=-1 where operation_id=?`), source); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}

func (s *Store) operationRelatedNodes(ctx context.Context, tx *sql.Tx, id util.UUID) ([]util.UUID, error) {
	rows, err := s.queryTx(ctx, tx, s.bind(`select node_id from server_operation_related_nodes where operation_id=?`), id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []util.UUID
	for rows.Next() {
		var node util.UUID
		if err = rows.Scan(&node); err != nil {
			return nil, err
		}
		ids = append(ids, node)
	}
	return ids, rows.Err()
}
