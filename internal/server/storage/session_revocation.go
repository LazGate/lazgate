package store

import (
	"sort"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
)

func (s *SQLStore) sessionIDsByIdentity(identityID, exceptSessionID util.UUID) ([]util.UUID, error) {
	if s.authDB == nil {
		return nil, nil
	}
	query := `select id from auth_sessions where status=? and identity_id=?`
	args := []any{model.StatusActive, identityID}
	if !exceptSessionID.IsZero() {
		query += ` and id!=?`
		args = append(args, exceptSessionID)
	}
	rows, err := s.authQuery(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []util.UUID
	for rows.Next() {
		var id util.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func (s *SQLStore) revokeIdentitySessions(identityID, exceptSessionID util.UUID) error {
	ids, err := s.sessionIDsByIdentity(identityID, exceptSessionID)
	if err != nil {
		return err
	}
	// Acquire a stable set in a consistent order before starting the transaction.
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	var changes []*sessionstreams.Change
	for _, id := range ids {
		change := s.sessionStreams.LockSession(id)
		change.Remove()
		changes = append(changes, change)
	}
	defer func() {
		for i := len(changes) - 1; i >= 0; i-- {
			changes[i].Finish()
		}
	}()

	return s.revokeSessions(ids)
}

// The caller owns each affected SessionInfo mutex.
func (s *SQLStore) revokeSessions(ids []util.UUID) error {

	tx, err := s.authDBOrMain().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	at := ts(now())
	// The affected set is fixed before locking. A newly created session belongs
	// to a later login; never revoke it in SQL without also owning its lock.
	for _, id := range ids {
		if _, err = tx.Exec(s.rebind(`update auth_sessions set status=?,updated_at=? where id=?`), s.sqlArgs(model.StatusDeleted, at, id)...); err != nil {
			return err
		}
		if _, err = tx.Exec(s.rebind(`update auth_refresh_tokens set status=?,updated_at=? where session_id=? and status in (?,?)`), s.sqlArgs(model.AuthRefreshTokenStatusRevoked, at, id, model.AuthRefreshTokenStatusActive, model.AuthRefreshTokenStatusRotated)...); err != nil {
			return err
		}
	}
	return tx.Commit()
}
