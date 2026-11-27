package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/persistence"
	"laz/internal/common/util"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"laz/internal/common/persistence/sqlutil"

	_ "modernc.org/sqlite"
)

type DB struct {
	agentSettings     atomic.Pointer[commonproto.AgentSettings]
	prepared          preparedSQL
	telemetryWakeOnce sync.Once
	telemetryWake     chan struct{}
	rebind            func(string) string
	db                *sql.DB
	dialect           persistence.Dialect
}

type AuthUser struct {
	ConnectionID util.UUID       `json:"connection_id"`
	NativeAuthID string          `json:"native_auth_id"`
	NativeMeta   json.RawMessage `json:"native_meta"`
}

type UsageRecord struct {
	ConnectionID util.UUID `json:"connection_id"`
	TXBytes      int64     `json:"tx_bytes"`
	RXBytes      int64     `json:"rx_bytes"`
}

type TrafficSnapshot struct {
	InvocationID string
	CollectedMS  int64
	Records      []UsageRecord
}

type ConnectionTrafficState struct {
	ConnectionID    util.UUID
	ObservedRXBytes int64
	ObservedTXBytes int64
	ObservedMS      int64
	InvocationID    string
}

var ErrNotFound = errors.New("not found")

func Open(path string) (*DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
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

func openSQL(db *sql.DB, dialect persistence.Dialect) (*DB, error) {
	rebind, err := sqlutil.NewRebinder(dialect)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	st := &DB{db: db, dialect: dialect, rebind: rebind}
	if err := applyMigrations(db, dialect); err != nil {
		_ = db.Close()
		return nil, err
	}
	policy, err := st.LoadAgentSettings(context.Background())
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	st.agentSettings.Store(policy)
	return st, nil
}

func (s *DB) Close() error {
	return errors.Join(s.prepared.close(), s.db.Close())
}

func (s *DB) UpsertAuthUser(ctx context.Context, user AuthUser) error {
	if user.ConnectionID.IsZero() || user.NativeAuthID == "" {
		return errors.New("auth user requires connection UUID and native auth ID")
	}
	_, err := s.exec(ctx, `insert into auth_users(connection_id, native_auth_id, native_meta)
values(?, ?, ?)
on conflict(connection_id) do update set native_auth_id = excluded.native_auth_id, native_meta = excluded.native_meta`,
		user.ConnectionID, user.NativeAuthID, string(user.NativeMeta))
	return err
}

func (s *DB) DeleteAuthUser(ctx context.Context, connectionID util.UUID) error {
	_, err := s.exec(ctx, `delete from auth_users where connection_id = ?`, connectionID)
	return err
}

func (s *DB) GetAuthUserByConnectionID(ctx context.Context, connectionID util.UUID) (AuthUser, error) {
	row := s.queryRow(ctx, `select connection_id, native_auth_id, native_meta from auth_users where connection_id = ?`, connectionID)
	return scanAuthUser(row)
}

func (s *DB) GetAuthUserByNativeAuthID(ctx context.Context, nativeID string) (AuthUser, error) {
	return scanAuthUser(s.queryRow(ctx, `select connection_id, native_auth_id, native_meta from auth_users where native_auth_id = ?`, nativeID))
}

func (s *DB) GetConnectionIDByNativeAuthID(ctx context.Context, nativeID string) (util.UUID, error) {
	var id util.UUID
	err := s.queryRow(ctx, `select connection_id from auth_users where native_auth_id = ?`, nativeID).Scan(strictUUID{&id})
	if errors.Is(err, sql.ErrNoRows) {
		return util.UUID{}, ErrNotFound
	}
	return id, err
}

func (s *DB) ListAuthUserIDs(ctx context.Context) ([]util.UUID, error) {
	rows, err := s.query(ctx, `select connection_id from auth_users order by connection_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []util.UUID
	for rows.Next() {
		var id util.UUID
		if err := rows.Scan(strictUUID{&id}); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

const AuthIdentityBatchSize = 500

type AuthIdentity struct {
	ConnectionID util.UUID
	NativeAuthID string
}

func authIDArgs(ids []util.UUID) ([]any, error) {
	if len(ids) > AuthIdentityBatchSize {
		return nil, errors.New("auth identity batch exceeds 500")
	}
	args := make([]any, len(ids))
	for i, id := range ids {
		if id.IsZero() {
			return nil, errors.New("auth identity requires connection UUID")
		}
		args[i] = id
	}
	return args, nil
}

func (s *DB) GetAuthIdentities(ctx context.Context, ids []util.UUID) ([]AuthIdentity, error) {
	args, err := authIDArgs(ids)
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	rows, err := s.query(ctx, `select connection_id, native_auth_id from auth_users where connection_id in (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuthIdentity
	for rows.Next() {
		var u AuthIdentity
		if err := rows.Scan(strictUUID{&u.ConnectionID}, &u.NativeAuthID); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *DB) DeleteAuthUsers(ctx context.Context, ids []util.UUID) error {
	args, err := authIDArgs(ids)
	if err != nil || len(ids) == 0 {
		return err
	}
	_, err = s.exec(ctx, `delete from auth_users where connection_id in (`+strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")+`)`, args...)
	return err
}

func (s *DB) GetState(ctx context.Context, key string) (string, error) {
	var value string
	err := s.queryRow(ctx, `select value from sync_state where key = ?`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	}
	return value, err
}

func (s *DB) SetState(ctx context.Context, key, value string) error {
	_, err := s.exec(ctx, `insert into sync_state(key, value) values(?, ?) on conflict(key) do update set value = excluded.value`, key, value)
	return err
}

func scanAuthUser(scanner interface{ Scan(...any) error }) (AuthUser, error) {
	var user AuthUser
	var meta string
	err := scanner.Scan(strictUUID{&user.ConnectionID}, &user.NativeAuthID, &meta)
	user.NativeMeta = json.RawMessage(meta)
	if errors.Is(err, sql.ErrNoRows) {
		return AuthUser{}, ErrNotFound
	}
	return user, err
}

func (s *DB) bind(query string) string {
	return s.rebind(query)
}

func (s *DB) exec(ctx context.Context, query string, args ...any) (sql.Result, error) {
	stmt, err := s.statement(ctx, query)
	if err != nil {
		return nil, err
	}
	return stmt.ExecContext(ctx, s.sqlArgs(args...)...)
}

func (s *DB) query(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	stmt, err := s.statement(ctx, query)
	if err != nil {
		return nil, err
	}
	return stmt.QueryContext(ctx, s.sqlArgs(args...)...)
}

func (s *DB) queryRow(ctx context.Context, query string, args ...any) interface{ Scan(...any) error } {
	stmt, err := s.statement(ctx, query)
	if err != nil {
		return scanError{err}
	}
	return stmt.QueryRowContext(ctx, s.sqlArgs(args...)...)
}
