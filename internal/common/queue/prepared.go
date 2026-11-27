package queue

import (
	"context"
	"database/sql"
	"errors"
	"sync"

	"laz/internal/common/persistence"
)

// preparedSQL owns reusable DB statements. Never hold mu while waiting for a
// connection: a transaction may need another cached statement to release it.
type preparedSQL struct {
	mu         sync.Mutex
	statements map[string]*sql.Stmt
	closed     bool
}

func (s *SQLStore) statement(ctx context.Context, query string) (*sql.Stmt, error) {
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

type scanError struct{ err error }

func (e scanError) Scan(...any) error { return e.err }

func (s *SQLStore) leaseSQL(table, filter string) [4]string {
	query := `select actor_id, id, type, status, available_at_ms, expiration_base_ms, created_at_ms, payload, result, error
from ` + table + `
where actor_id = ? and status = ? and available_at_ms <= ? and ` + filter + `
order by available_at_ms, id limit ?`
	if s.dialect == persistence.DialectPostgres {
		query += ` for update skip locked`
	}
	return [4]string{
		`update ` + table + ` set status=status where id is null`,
		query,
		`update ` + table + ` set status=?,terminal_at_ms=?,error=? where actor_id=? and id=?`,
		`update ` + table + ` set status = ?, available_at_ms = ?, attempts = attempts + 1 where actor_id = ? and id = ?`,
	}
}
