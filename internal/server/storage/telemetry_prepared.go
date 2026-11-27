package store

import (
	"database/sql"
	"errors"
	"strings"
	"sync"
)

const telemetryStatementLimit = 64

type telemetryStatements struct {
	mu     sync.Mutex
	items  map[string]*sql.Stmt
	closed bool
}

func (c *telemetryStatements) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	for _, stmt := range c.items {
		_ = stmt.Close()
	}
	c.items = nil
}

// Prepare before starting a transaction: SQLite may have only one connection.
// Once the cache is full, additional shapes are temporary, never evicting an
// in-use statement. The caller closes temporary handles after its transaction.
func (s *SQLStore) prepareTelemetry(queries []string) (map[string]*sql.Stmt, func(), error) {
	result := make(map[string]*sql.Stmt, len(queries))
	var temporary []*sql.Stmt
	cleanup := func() {
		for _, stmt := range temporary {
			_ = stmt.Close()
		}
	}
	c := &s.telemetryStatements
	for _, query := range queries {
		if result[query] != nil {
			continue
		}
		c.mu.Lock()
		stmt, closed := c.items[query], c.closed
		c.mu.Unlock()
		if closed {
			cleanup()
			return nil, func() {}, errors.New("telemetry store is closed")
		}
		if stmt == nil {
			var err error
			stmt, err = s.db.Prepare(s.rebind(query))
			if err != nil {
				cleanup()
				return nil, func() {}, err
			}
			c.mu.Lock()
			if c.closed {
				c.mu.Unlock()
				_ = stmt.Close()
				cleanup()
				return nil, func() {}, errors.New("telemetry store is closed")
			}
			if existing := c.items[query]; existing != nil {
				_ = stmt.Close()
				stmt = existing
			} else if len(c.items) < telemetryStatementLimit {
				if c.items == nil {
					c.items = make(map[string]*sql.Stmt)
				}
				c.items[query] = stmt
			} else {
				temporary = append(temporary, stmt)
			}
			c.mu.Unlock()
		}
		result[query] = stmt
	}
	return result, cleanup, nil
}

func batchValues(count int, value string) string {
	return strings.TrimSuffix(strings.Repeat(value+",", count), ",")
}

func usageInsertSQL(count int) string {
	return `insert into usage_records(request_id, connection_id, node_instance_id, from_ms, to_ms, received_at_ms, tx_bytes, rx_bytes) values ` + batchValues(count, "(?,?,?,?,?,?,?,?)")
}

func usageTotalsSQL(count int) string {
	return `insert into connection_usage_totals(connection_id, tx_bytes, rx_bytes, updated_at_ms) values ` + batchValues(count, "(?,?,?,?)") + `
on conflict(connection_id) do update set tx_bytes = connection_usage_totals.tx_bytes + excluded.tx_bytes, rx_bytes = connection_usage_totals.rx_bytes + excluded.rx_bytes, updated_at_ms = excluded.updated_at_ms
returning connection_id,tx_bytes,rx_bytes,updated_at_ms`
}

func onlineInsertSQL(count int) string {
	return `insert into node_online_connections(node_instance_id, native_auth_id, connection_id, count, first_seen_at, last_seen_at, received_at_ms) values ` + batchValues(count, "(?,?,?,?,?,?,?)") + ` on conflict(node_instance_id, native_auth_id) do update set connection_id = excluded.connection_id, count = excluded.count, last_seen_at = excluded.last_seen_at, received_at_ms = excluded.received_at_ms`
}
