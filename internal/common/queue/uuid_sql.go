package queue

import (
	"context"
	"database/sql"
	"laz/internal/common/persistence"
	"laz/internal/common/util"
)

// SQLArgs preserves SQLite's binary representation while letting pgx bind UUIDs.
func SQLArgs(dialect persistence.Dialect, args []any) []any {
	for i, arg := range args {
		if id, ok := arg.(util.UUID); ok {
			if id.IsZero() {
				args[i] = nil
			} else if dialect == persistence.DialectPostgres {
				args[i] = id.String()
			} else {
				args[i] = id.Bytes()
			}
		}
	}
	return args
}

func (s *SQLStore) execTx(ctx context.Context, tx *sql.Tx, query string, args ...any) (sql.Result, error) {
	stmt, err := s.statement(ctx, query)
	if err != nil {
		return nil, err
	}
	bound := tx.StmtContext(ctx, stmt)
	defer bound.Close()
	return bound.ExecContext(ctx, SQLArgs(s.dialect, args)...)
}

func (s *SQLStore) queryTx(ctx context.Context, tx *sql.Tx, query string, args ...any) (*sql.Rows, error) {
	stmt, err := s.statement(ctx, query)
	if err != nil {
		return nil, err
	}
	// The transaction owns this binding until commit/rollback; rows outlive us.
	return tx.StmtContext(ctx, stmt).QueryContext(ctx, SQLArgs(s.dialect, args)...)
}
