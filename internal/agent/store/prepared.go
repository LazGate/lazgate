package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"sync"

	"laz/internal/common/persistence"
	"laz/internal/common/util"
)

// Never hold mu while waiting for a connection: a transaction may need a
// cached statement before it can release the sole SQLite connection.
type preparedSQL struct {
	mu         sync.Mutex
	statements map[string]*sql.Stmt
	closed     bool
}

func (s *DB) statement(ctx context.Context, query string) (*sql.Stmt, error) {
	p := &s.prepared
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		return nil, sql.ErrConnDone
	}
	stmt := p.statements[query]
	p.mu.Unlock()
	if stmt != nil {
		return stmt, nil
	}
	stmt, err := s.db.PrepareContext(ctx, s.bind(query))
	if err != nil {
		return nil, err
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		_ = stmt.Close()
		return nil, sql.ErrConnDone
	}
	if existing := p.statements[query]; existing != nil {
		_ = stmt.Close()
		return existing, nil
	}
	if p.statements == nil {
		p.statements = make(map[string]*sql.Stmt)
	}
	p.statements[query] = stmt
	return stmt, nil
}

func (p *preparedSQL) close() error {
	p.mu.Lock()
	p.closed = true
	statements := p.statements
	p.statements = nil
	p.mu.Unlock()
	var err error
	for _, stmt := range statements {
		err = errors.Join(err, stmt.Close())
	}
	return err
}

// Transaction callers must prepare every query before BeginTx.
func (s *DB) prepareAll(ctx context.Context, queries ...string) (map[string]*sql.Stmt, error) {
	out := make(map[string]*sql.Stmt, len(queries))
	for _, q := range queries {
		if out[q] != nil {
			continue
		}
		stmt, err := s.statement(ctx, q)
		if err != nil {
			return nil, err
		}
		out[q] = stmt
	}
	return out, nil
}

type scanError struct{ err error }

func (e scanError) Scan(...any) error { return e.err }

func (s *DB) sqlArgs(args ...any) []any {
	for i, arg := range args {
		if id, ok := arg.(util.UUID); ok {
			if id.IsZero() {
				args[i] = nil
			} else if s.dialect == persistence.DialectPostgres {
				args[i] = id.String()
			} else {
				args[i] = id.Bytes()
			}
		}
	}
	return args
}

type strictUUID struct{ id *util.UUID }

func (v strictUUID) Scan(value any) error {
	if err := v.id.Scan(value); err != nil {
		return err
	}
	if v.id.IsZero() {
		return errors.New("required UUID is null")
	}
	return nil
}

const batchVariables = 900

// Power-of-two buckets bound cache growth; NULL padding cannot match IN keys.
func boundedIN(args []any) (string, []any) {
	size := 1
	for size < len(args) && size < batchVariables {
		size = min(size*2, batchVariables)
	}
	padded := make([]any, size)
	copy(padded, args)
	return strings.TrimSuffix(strings.Repeat("?,", size), ","), padded
}
