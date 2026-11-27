package store

import (
	"context"
	"errors"

	"laz/internal/common/util"
)

func (s *DB) DeferTelemetryRepairs(ctx context.Context, ids []util.UUID, at int64) error {
	return s.updateTelemetryBatch(ctx, ids, `update telemetry_reports set repair_at_ms=? where id=?`, at)
}

func (s *DB) DeleteTelemetryReports(ctx context.Context, ids []util.UUID) error {
	return s.updateTelemetryBatch(ctx, ids, `delete from telemetry_reports where id=?`)
}

func (s *DB) updateTelemetryBatch(ctx context.Context, ids []util.UUID, query string, prefix ...any) error {
	if len(ids) == 0 {
		return nil
	}
	for _, id := range ids {
		if id.IsZero() {
			return errors.New("telemetry report ID is required")
		}
	}
	stmt, err := s.statement(ctx, query)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	bound := tx.StmtContext(ctx, stmt)
	for _, id := range ids {
		args := append(append([]any{}, prefix...), id)
		if _, err = bound.ExecContext(ctx, s.sqlArgs(args...)...); err != nil {
			return err
		}
	}
	return tx.Commit()
}
