package transport

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"time"
)

func (s *Store) RecordCleanupReceipt(ctx context.Context, message, installation util.UUID) error {
	result, err := s.exec(ctx, s.bind(`insert into server_operation_cleanup_receipts(operation_id,installation_id,observed_at_ms) select id,?,? from server_operations where current_message_id=? and lock_key is not null on conflict(operation_id,installation_id) do nothing`), installation, time.Now().UnixMilli(), message)
	if err != nil {
		return err
	}
	n, _ := result.RowsAffected()
	if n == 0 {
		ok, err := s.CleanupReceipt(ctx, message, installation)
		if err != nil {
			return err
		}
		if !ok {
			return errors.New("cleanup acknowledgement belongs to an obsolete attempt")
		}
	}
	return nil
}
func (s *Store) CleanupReceipt(ctx context.Context, message, installation util.UUID) (bool, error) {
	var n int
	err := s.queryRow(ctx, s.bind(`select count(*) from server_operation_cleanup_receipts r join server_operations o on o.id=r.operation_id where o.current_message_id=? and r.installation_id=?`), message, installation).Scan(&n)
	return n > 0, err
}
func (s *Store) OperationCleanupObserved(ctx context.Context, message util.UUID) (bool, error) {
	var n int
	err := s.queryRow(ctx, s.bind(`select count(*) from server_operation_cleanup_receipts r join server_operations o on o.id=r.operation_id where o.current_message_id=? and o.kind in ('vpn.cleanup','hysteria2.uninstall')`), message).Scan(&n)
	return n > 0, err
}

// Check the journal before the host gives up its last management login.
func (s *Store) CheckCleanupReceiptOperation(ctx context.Context, operation util.UUID) error {
	var found int
	return s.queryRow(ctx, s.bind("select 1 from server_operations where id=? and lock_key is not null and kind in ('vpn.cleanup','hysteria2.uninstall')"), operation).Scan(&found)
}

// ReceiveCleanupReceipt accepts the immutable operation binding even if a new
// queue message took over after the original SSH stream disappeared.
func (s *Store) ReceiveCleanupReceipt(ctx context.Context, receipt provisioning.CleanupResult) error {
	rows, err := receipt.StageActions()
	if err != nil {
		return err
	}
	operation, installation, started := receipt.Operation, receipt.Installation, receipt.StartedAtMS
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UnixMilli()
	result, err := s.execTx(ctx, tx, s.bind(`insert into server_operation_cleanup_receipts(operation_id,installation_id,observed_at_ms)
 select id,?,? from server_operations where id=? and kind in ('vpn.cleanup','hysteria2.uninstall')
 on conflict(operation_id,installation_id) do nothing`), installation, now, operation)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		var exists int
		if err = s.queryRowTx(ctx, tx, s.bind("select count(*) from server_operation_cleanup_receipts where operation_id=? and installation_id=?"), operation, installation).Scan(&exists); err != nil {
			return err
		}
		if exists != 1 {
			return errors.New("unknown cleanup operation")
		}
	}
	// The SSH run keeps its observed error. The independently delivered result
	// gets its own confirmation card, atomically with the panel receipt.
	if started <= 0 || started > now {
		started = now
	}
	id := operation.Derive("cleanup-receipt/" + installation.String())
	var imported int
	if err = s.queryRowTx(ctx, tx, s.bind("select count(*) from server_operation_actions where id=? and operation_id=?"), id, operation).Scan(&imported); err != nil {
		return err
	}
	if imported != 0 {
		return nil
	}
	step := "cleanup.confirm." + id.String()
	rows = append(rows, provisioning.Action{ID: id, Step: step, Kind: "cleanup_stage", Name: "confirm", Executor: "LazGate", StartedAtMS: started, FinishedAtMS: now, State: "done"},
		provisioning.Action{ID: id.Derive("delivery"), Step: step, Kind: "http", Name: "Получение сохранённого результата с VPS", Command: "POST /api/v1/vpn-cleanup/receipt", HTTPStatus: 200, Executor: "VPS", StartedAtMS: started, FinishedAtMS: now, State: "done"})
	for _, row := range rows {
		if err = s.writeOperationAction(ctx, tx, operation, row); err != nil {
			return err
		}
	}
	if err = s.operationChanged(ctx, tx, operation); err != nil {
		return err
	}
	return s.commitOutbox(tx)
}
