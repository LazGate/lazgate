package store

import (
	"context"
	"strings"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/sessionstreams"
)

const AuthHistoryRetention = 30 * 24 * time.Hour
const authCleanupBatchSize = 500

func (s *SecureStore) CleanupAuthSessionsBatch(ctx context.Context, at time.Time) (int, int, error) {
	return s.inner.CleanupAuthSessionsBatch(ctx, at)
}

// The refresh deadline supersedes access expiry; the absolute deadline caps it.
const authCleanupPredicate = `(coalesce(refresh_expires_at, expires_at) < ? or refresh_absolute_until < ? or (status = 'deleted' and updated_at < ?))`

// CleanupAuthSessionsBatch removes a session and its complete rotation history
// atomically. Session locks follow the same UUID order as identity revocation.
func (s *SQLStore) CleanupAuthSessionsBatch(ctx context.Context, at time.Time) (int, int, error) {
	// Whole-second cutoff avoids RFC3339Nano's variable fractional precision.
	cutoff := at.Add(-AuthHistoryRetention).UTC().Truncate(time.Second).Format("2006-01-02T15:04:05.000000000Z")
	db := s.authDBOrMain()
	rows, err := db.QueryContext(ctx, s.rebind(`select id from auth_sessions where `+authCleanupPredicate+` order by id limit ?`), cutoff, cutoff, cutoff, authCleanupBatchSize)
	if err != nil {
		return 0, 0, err
	}
	var ids []util.UUID
	for rows.Next() {
		var id util.UUID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return 0, 0, err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(ids) == 0 {
		return 0, 0, err
	}
	changes := make(map[util.UUID]*sessionstreams.Change, len(ids))
	for _, id := range ids {
		changes[id] = s.sessionStreams.LockSession(id)
	}
	defer func() {
		for i := len(ids) - 1; i >= 0; i-- {
			changes[ids[i]].Finish()
		}
	}()
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback()
	args := []any{cutoff, cutoff, cutoff}
	for _, id := range ids {
		args = append(args, id)
	}
	marks := strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",")
	// A refresh may have won the lock after candidate selection: recheck in SQL.
	rows, err = tx.QueryContext(ctx, s.rebind(`select id from auth_sessions where `+authCleanupPredicate+` and id in (`+marks+`)`), s.sqlArgs(args...)...)
	if err != nil {
		return 0, 0, err
	}
	var eligible []util.UUID
	for rows.Next() {
		var id util.UUID
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return 0, 0, err
		}
		eligible = append(eligible, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(eligible) == 0 {
		return 0, 0, err
	}
	args = nil
	for _, id := range eligible {
		args = append(args, id)
	}
	marks = strings.TrimSuffix(strings.Repeat("?,", len(args)), ",")
	result, err := tx.ExecContext(ctx, s.rebind(`delete from auth_refresh_tokens where session_id in (`+marks+`)`), s.sqlArgs(args...)...)
	if err != nil {
		return 0, 0, err
	}
	tokens, err := result.RowsAffected()
	if err != nil {
		return 0, 0, err
	}
	if _, err = tx.ExecContext(ctx, s.rebind(`delete from auth_sessions where id in (`+marks+`)`), s.sqlArgs(args...)...); err != nil {
		return 0, 0, err
	}
	if err = tx.Commit(); err != nil {
		return 0, 0, err
	}
	for _, id := range eligible {
		changes[id].Remove()
	}
	return len(eligible), int(tokens), nil
}
