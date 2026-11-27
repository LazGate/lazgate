package store

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
	"laz/internal/server/common/storageerrors"
	"sort"
)

// Login and password mutations share this lock in the single server process.
// The CLI uses that process's private control socket, never writes its DB directly.
func (s *SQLStore) LockAdminAuth() func() {
	s.adminAuthMu.Lock()
	return s.adminAuthMu.Unlock
}

// SetAdminPassword is called with LockAdminAuth held. Held password-change
// sessions are revoked too, so an earlier temporary password cannot be reused.
func (s *SQLStore) SetAdminPassword(id util.UUID, hash string, mustChange bool, keep util.UUID) error {
	rows, err := s.authQuery(`select id from auth_sessions where identity_id=? and status!=?`, id, model.StatusDeleted)
	if err != nil {
		return err
	}
	var ids []util.UUID
	for rows.Next() {
		var sid util.UUID
		if err = rows.Scan(&sid); err != nil {
			rows.Close()
			return err
		}
		if sid != keep {
			ids = append(ids, sid)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i].String() < ids[j].String() })
	changes := make([]*sessionstreams.Change, 0, len(ids))
	for _, sid := range ids {
		changes = append(changes, s.sessionStreams.LockSession(sid))
	}
	defer func() {
		for i := len(changes) - 1; i >= 0; i-- {
			changes[i].Finish()
		}
	}()
	tx, err := s.authDBOrMain().Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	at := ts(now())
	result, err := tx.Exec(s.rebind(`update auth_identities set must_change_password=?,updated_at=? where id=? and kind=? and status=?`), s.sqlArgs(boolInt(mustChange), at, id, model.AuthIdentityKindAdmin, model.StatusActive)...)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return storageerrors.ErrNotFound
	}
	result, err = tx.Exec(s.rebind(`update auth_credentials set secret_hash=?,failed_attempts=0,locked_until=null,status=?,updated_at=? where identity_id=? and type=? and status!=?`), s.sqlArgs(hash, model.StatusActive, at, id, model.AuthCredentialTypePassword, model.StatusDeleted)...)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil {
		return err
	} else if n != 1 {
		return storageerrors.ErrNotFound
	}
	for _, sid := range ids {
		if _, err = tx.Exec(s.rebind(`update auth_sessions set status=?,updated_at=? where id=?`), s.sqlArgs(model.StatusDeleted, at, sid)...); err != nil {
			return err
		}
		if _, err = tx.Exec(s.rebind(`update auth_refresh_tokens set status=?,updated_at=? where session_id=? and status in (?,?)`), s.sqlArgs(model.AuthRefreshTokenStatusRevoked, at, sid, model.AuthRefreshTokenStatusActive, model.AuthRefreshTokenStatusRotated)...); err != nil {
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	// Do not close streams before commit: a failed reset must leave access intact.
	for _, change := range changes {
		change.Remove()
	}
	return nil
}
