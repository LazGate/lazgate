package queue

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"laz/internal/common/diagnostics"
	"laz/internal/common/persistence"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"laz/internal/common/persistence/sqlutil"
	"laz/internal/common/util"

	_ "modernc.org/sqlite"
)

type SQLStore struct {
	rebind   func(string) string
	db       *sql.DB
	dialect  persistence.Dialect
	prepared preparedSQL
	wakeOnce sync.Once
	wake     chan struct{}
}

func (s *SQLStore) Quarantine(ctx context.Context, m Message, reason string) error {
	if err := m.ValidateIdentity(); err != nil {
		return err
	}
	_, err := s.exec(ctx, `update transport_outbox_messages set terminal_at_ms=case when status='failed' then terminal_at_ms else ? end,status=?,error=? where actor_id=? and id=?`, time.Now().UnixMilli(), string(StatusFailed), reason, m.ActorID, m.ID)
	return err
}

func OpenSQLite(path string) (*SQLStore, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`pragma journal_mode = wal; pragma busy_timeout = 5000;`); err != nil {
		_ = db.Close()
		return nil, err
	}
	return openSQL(db, persistence.DialectSQLite)
}

func OpenPostgres(databaseURL string) (*SQLStore, error) {
	db, err := sql.Open("pgx", databaseURL)
	if err != nil {
		return nil, err
	}
	return openSQL(db, persistence.DialectPostgres)
}

func openSQL(db *sql.DB, dialect persistence.Dialect) (*SQLStore, error) {
	rebind, err := sqlutil.NewRebinder(dialect)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	st := &SQLStore{db: db, dialect: dialect, rebind: rebind}
	if err := applyMigrations(db, dialect); err != nil {
		_ = db.Close()
		return nil, err
	}
	return st, nil
}

func (s *SQLStore) Close() error {
	return errors.Join(s.prepared.close(), s.db.Close())
}

func (s *SQLStore) DB() *sql.DB {
	return s.db
}

func (s *SQLStore) Dialect() persistence.Dialect {
	return s.dialect
}

func (s *SQLStore) Enqueue(ctx context.Context, msg Message) error {
	return s.enqueue(ctx, "transport_outbox_messages", msg)
}

func (s *SQLStore) EnqueueIfAbsent(ctx context.Context, msg Message) error {
	return s.enqueueIfAbsent(ctx, "transport_outbox_messages", msg)
}

func (s *SQLStore) enqueue(ctx context.Context, table string, msg Message) error {
	return s.writeMessage(ctx, table, msg, true)
}

func (s *SQLStore) enqueueIfAbsent(ctx context.Context, table string, msg Message) error {
	return s.writeMessage(ctx, table, msg, false)
}

func (s *SQLStore) writeMessage(ctx context.Context, table string, msg Message, replace bool) error {
	args, err := messageArgs(msg)
	if err != nil {
		return err
	}
	result, err := s.exec(ctx, writeMessageSQL(table, replace), args...)
	s.notifyChanged(result, err)
	return err
}

func messageArgs(msg Message) ([]any, error) {
	msg.Error = diagnostics.Text(msg.Error)
	if err := msg.ValidateIdentity(); err != nil {
		return nil, err
	}
	if err := msg.ValidateExpiry(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	if msg.CreatedAt.IsZero() {
		msg.CreatedAt = now
	}
	if msg.AvailableAt.IsZero() {
		msg.AvailableAt = msg.CreatedAt
	}
	if msg.Status == "" {
		msg.Status = StatusPending
	}
	return []any{msg.ActorID, msg.ID, msg.Type, string(msg.Status), TimeMS(msg.AvailableAt), TimeMS(msg.ExpirationBase), TimeMS(msg.CreatedAt), msg.Payload, msg.ResultPayload, msg.Error, TerminalAt(msg.Status, now)}, nil
}

func writeMessageSQL(table string, replace bool) string {
	conflict := "on conflict(actor_id, id) do nothing"
	if replace {
		conflict = "on conflict(actor_id, id) do update set type = excluded.type, terminal_at_ms = case when " + table + ".status = excluded.status then " + table + ".terminal_at_ms else excluded.terminal_at_ms end, status = excluded.status, available_at_ms = excluded.available_at_ms, expiration_base_ms = excluded.expiration_base_ms, payload = excluded.payload, result = excluded.result, error = excluded.error"
	}
	return `insert into ` + table + `(actor_id, id, type, status, available_at_ms, expiration_base_ms, created_at_ms, payload, result, error, terminal_at_ms)
values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
` + conflict
}

func (s *SQLStore) LeasePending(ctx context.Context, actor util.UUID, limit int, leaseFor time.Duration, policy ExpirationPolicy) ([]Message, error) {
	return s.leasePending(ctx, "transport_outbox_messages", actor, limit, leaseFor, policy)
}

func (s *SQLStore) leasePending(ctx context.Context, table string, actor util.UUID, limit int, leaseFor time.Duration, policy ExpirationPolicy) ([]Message, error) {
	if actor.IsZero() {
		return nil, errors.New("actor ID is required")
	}
	if limit <= 0 {
		limit = 100
	}
	now := time.Now().UTC()
	nowMS := now.UnixMilli()
	leaseUntilMS := now.Add(leaseFor).UnixMilli()
	filter, filterArgs := policy.FilterSQL("", now, false)
	queries := s.leaseSQL(table, filter)
	// Prepare before BeginTx: SQLite may have only one connection.
	for _, query := range queries {
		if _, err := s.statement(ctx, query); err != nil {
			return nil, err
		}
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if s.dialect == persistence.DialectSQLite {
		if _, err := s.execTx(ctx, tx, queries[0]); err != nil {
			return nil, err
		}
	}
	args := append([]any{actor, string(StatusPending), nowMS}, filterArgs...)
	args = append(args, limit)
	rows, err := s.queryTx(ctx, tx, queries[1], args...)
	if err != nil {
		return nil, err
	}
	var out, corrupt []Message
	for rows.Next() {
		msg, err := scanMessage(rows)
		if err != nil {
			if errors.Is(err, errMessageEncoding) {
				corrupt = append(corrupt, msg)
				continue
			}
			rows.Close()
			return nil, err
		}
		msg.Deadline = policy.Deadline(msg)
		out = append(out, msg)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	for _, msg := range corrupt {
		if _, err := s.execTx(ctx, tx, queries[2], string(StatusFailed), nowMS, "corrupt message encoding", msg.ActorID, msg.ID); err != nil {
			return nil, err
		}
		slog.Error("queue message quarantined", "actor_id", msg.ActorID, "message_id", msg.ID, "error", "invalid binary storage type")
	}
	for _, msg := range out {
		if _, err := s.execTx(ctx, tx, queries[3],
			string(StatusInFlight), leaseUntilMS, msg.ActorID, msg.ID); err != nil {
			return nil, err
		}
	}
	return out, tx.Commit()
}

func (s *SQLStore) MarkApplied(ctx context.Context, id util.UUID, result []byte) error {
	return s.markDone(ctx, "transport_outbox_messages", id, StatusApplied, result, "")
}

func (s *SQLStore) MarkAcked(ctx context.Context, id util.UUID, result []byte) error {
	return s.markDone(ctx, "transport_outbox_messages", id, StatusAcked, result, "")
}

func (s *SQLStore) MarkFailed(ctx context.Context, id util.UUID, errMsg string, retryAt time.Time) error {
	errMsg = diagnostics.Text(errMsg)
	if id.IsZero() {
		return errors.New("message ID is required")
	}
	now := time.Now().UTC()
	status := StatusFailed
	available := retryAt
	if !retryAt.IsZero() {
		status = StatusPending
	}
	if available.IsZero() {
		available = now
	}
	result, err := s.exec(ctx, `update transport_outbox_messages set terminal_at_ms=case when status=? then terminal_at_ms else ? end, status = ?, available_at_ms = ?, error = ? where id = ? and status not in ('acked','applied','expired','superseded')`,
		string(status), TerminalAt(status, now), string(status), TimeMS(available), errMsg, id)
	if !retryAt.IsZero() {
		s.notifyChanged(result, err)
	}
	return err
}

func (s *SQLStore) MarkExpired(ctx context.Context, id util.UUID, errMsg string) error {
	return s.markDone(ctx, "transport_outbox_messages", id, StatusExpired, nil, errMsg)
}

func (s *SQLStore) markDone(ctx context.Context, table string, id util.UUID, status Status, result []byte, errMsg string) error {
	args, err := markDoneArgs(id, status, result, errMsg)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, markDoneSQL(table), args...)
	return err
}

func markDoneArgs(id util.UUID, status Status, result []byte, errMsg string) ([]any, error) {
	errMsg = diagnostics.Text(errMsg)
	if id.IsZero() {
		return nil, errors.New("message ID is required")
	}
	return []any{string(status), TerminalAt(status, time.Now()), string(status), result, errMsg, id}, nil
}

func markDoneSQL(table string) string {
	return `update ` + table + ` set terminal_at_ms=case when status=? then terminal_at_ms else ? end, status = ?, result = ?, error = ? where id = ?`
}

func (s *SQLStore) RequeueExpiredLeases(ctx context.Context, actor util.UUID, policy ExpirationPolicy) error {
	return s.requeueExpiredLeases(ctx, "transport_outbox_messages", actor, policy)
}

func (s *SQLStore) requeueExpiredLeases(ctx context.Context, table string, actor util.UUID, policy ExpirationPolicy) error {
	if actor.IsZero() {
		return errors.New("actor ID is required")
	}
	now := time.Now().UTC()
	nowMS := now.UnixMilli()
	live, liveArgs := policy.FilterSQL("", now, false)
	args := append([]any{string(StatusPending), actor, string(StatusInFlight), nowMS}, liveArgs...)
	result, err := s.exec(ctx, `update `+table+` set status=? where actor_id=? and status=? and available_at_ms<=? and `+live, args...)
	s.notifyChanged(result, err)
	if err != nil {
		return err
	}
	expired, expiredArgs := policy.FilterSQL("", now, true)
	args = append([]any{string(StatusExpired), nowMS, actor, string(StatusPending), string(StatusInFlight)}, expiredArgs...)
	_, err = s.exec(ctx, `update `+table+` set status=?,terminal_at_ms=? where actor_id=? and status in (?,?) and `+expired, args...)
	return err
}

func (s *SQLStore) Cleanup(ctx context.Context, policy CleanupPolicy) error {
	if err := s.cleanupOutbox(ctx, policy); err != nil {
		return err
	}
	return s.cleanupProcessed(ctx, policy.Processed)
}

func (s *SQLStore) cleanupOutbox(ctx context.Context, policy CleanupPolicy) error {
	const table = "transport_outbox_messages"
	nowMS := time.Now().UTC().UnixMilli()
	// Telemetry has a hard observation deadline, including retained payloads.
	// Domain receipts on the server independently protect committed accounting.
	if _, err := s.exec(ctx, `delete from `+table+` where type in ('traffic_batch','vpn_state') and expiration_base_ms<=?`, nowMS-policy.TelemetryRetention.Milliseconds()); err != nil {
		return err
	}
	rules := []cleanupRule{
		{StatusAcked, "auth_refresh", policy.AuthAckedTTL},
		{StatusApplied, "auth_refresh", policy.AuthAckedTTL},
		{StatusSuperseded, "auth_refresh", policy.AuthSupersededTTL},
		{StatusFailed, "auth_refresh", policy.AuthFailedTTL},
		{StatusExpired, "auth_refresh", policy.AuthFailedTTL},
		{StatusAcked, "runtime_command", policy.RuntimeAckedTTL},
		{StatusApplied, "runtime_command", policy.RuntimeAckedTTL},
		{StatusFailed, "runtime_command", policy.RuntimeFailedTTL},
		{StatusExpired, "runtime_command", policy.RuntimeFailedTTL},
		{StatusAcked, "online_snapshot", policy.OnlineAckedTTL},
		{StatusFailed, "online_snapshot", policy.OnlineFailedTTL},
		{StatusExpired, "online_snapshot", policy.OnlineFailedTTL},
		{StatusAcked, "traffic_batch", policy.TrafficAckedTTL},
		{StatusApplied, "traffic_batch", policy.TrafficAckedTTL},
		{StatusFailed, "traffic_batch", policy.TrafficFailedTTL},
		{StatusExpired, "traffic_batch", policy.TrafficFailedTTL},
		{StatusAcked, "", policy.DefaultAckedTTL},
		{StatusApplied, "", policy.DefaultAckedTTL},
		{StatusFailed, "", policy.DefaultFailedTTL},
		{StatusExpired, "", policy.DefaultExpiredTTL},
		{StatusSuperseded, "", policy.DefaultExpiredTTL},
	}
	for _, rule := range rules {
		switch rule.typ {
		case "auth_refresh":
			rule.typ = "node.auth.refresh"
		case "runtime_command":
			rule.typ = "node.restart"
		default:
			continue
		}
		rules = append(rules, rule)
	}
	return s.cleanupByRules(ctx, table, "terminal_at_ms", nowMS, rules)
}

type cleanupRule struct {
	status Status
	typ    string
	ttl    time.Duration
}

func (s *SQLStore) cleanupByRules(ctx context.Context, table, timeColumn string, nowMS int64, rules []cleanupRule) error {
	for _, rule := range rules {
		if rule.ttl <= 0 {
			continue
		}
		cutoff := nowMS - rule.ttl.Milliseconds()
		query := `delete from ` + table + ` where status=? and ` + timeColumn + `<=?`
		args := []any{string(rule.status), cutoff}
		if rule.typ != "" {
			query += " and type=?"
			args = append(args, rule.typ)
		} else {
			for _, specific := range rules {
				if specific.status == rule.status && specific.typ != "" {
					query += " and type<>?"
					args = append(args, specific.typ)
				}
			}
		}
		_, err := s.exec(ctx, query, args...)
		if err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLStore) bind(query string) string {
	return s.rebind(query)
}

func (s *SQLStore) exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	stmt, err := s.statement(ctx, query)
	if err != nil {
		return nil, err
	}
	return stmt.ExecContext(ctx, SQLArgs(s.dialect, args)...)
}

func (s *SQLStore) queryRow(ctx context.Context, query string, args ...any) interface{ Scan(...any) error } {
	stmt, err := s.statement(ctx, query)
	if err != nil {
		return scanError{err}
	}
	return stmt.QueryRowContext(ctx, SQLArgs(s.dialect, args)...)
}

func scanMessage(scanner interface{ Scan(...any) error }) (Message, error) {
	var msg Message
	var status string
	var availableMS, createdMS int64
	var baseMS sql.NullInt64
	var input, output binaryPayload
	err := scanner.Scan(&msg.ActorID, &msg.ID, &msg.Type, &status, &availableMS, &baseMS, &createdMS, &input, &output, &msg.Error)
	msg.Status = Status(status)
	msg.AvailableAt = timeFromMS(availableMS)
	msg.ExpirationBase = timeFromNullMS(baseMS)
	msg.CreatedAt = timeFromMS(createdMS)
	if err != nil {
		return msg, err
	}
	msg.Payload = input
	msg.ResultPayload = output
	return msg, nil
}

func scanProcessed(scanner interface{ Scan(...any) error }) (ProcessedMessage, error) {
	var msg ProcessedMessage
	var status string
	var output binaryPayload
	var processedMS int64
	err := scanner.Scan(&msg.ActorID, &msg.MessageID, &msg.Type, &status, &output, &msg.Error, &processedMS)
	msg.ProcessedAt = timeFromMS(processedMS)
	msg.Status = Status(status)
	if err != nil {
		return msg, err
	}
	msg.Result = output
	return msg, nil
}

var errMessageEncoding = errors.New("invalid queue binary storage type")

// database/sql otherwise silently converts text and numbers to byte slices.
type binaryPayload []byte

func (p *binaryPayload) Scan(value any) error {
	switch v := value.(type) {
	case nil:
		*p = nil
	case []byte:
		*p = append([]byte{}, v...)
	default:
		return fmt.Errorf("%w: %T", errMessageEncoding, value)
	}
	return nil
}

func TimeMS(t time.Time) int64 {
	return util.UnixMilli(t)
}

func timeFromMS(ms int64) time.Time {
	return util.FromUnixMilli(ms)
}

func timeFromNullMS(ms sql.NullInt64) time.Time {
	if !ms.Valid {
		return time.Time{}
	}
	return timeFromMS(ms.Int64)
}
