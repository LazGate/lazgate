package store

import (
	"database/sql"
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
	return s.changeWithRevocation(ids, nil)
}

// Lock the affected streams in a stable order. Publish their removal only
// after both the credential mutation and revocation commit.
func (s *SQLStore) changeWithRevocation(ids []util.UUID, mutate func(*sql.Tx) error) error {
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	var changes []*sessionstreams.Change
	for _, id := range ids {
		change := s.sessionStreams.LockSession(id)
		changes = append(changes, change)
	}
	defer func() {
		for i := len(changes) - 1; i >= 0; i-- {
			changes[i].Finish()
		}
	}()

	if err := s.revokeSessionsTx(ids, mutate); err != nil {
		return err
	}
	for _, change := range changes {
		change.Remove()
	}
	return nil
}

// The caller owns each affected SessionInfo mutex.
func (s *SQLStore) revokeSessionsTx(ids []util.UUID, mutate func(*sql.Tx) error) error {

	tx, err := s.authDBOrMain().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if mutate != nil {
		if err := mutate(tx); err != nil {
			return err
		}
	}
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
