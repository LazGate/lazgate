package transport

import (
	"context"
	"errors"
	"laz/internal/common/util"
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
