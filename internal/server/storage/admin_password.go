package store

import (
	"database/sql"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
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
	ids, err := s.adminSessionIDs(id, keep)
	if err != nil {
		return err
	}
	return s.changeWithRevocation(ids, func(tx *sql.Tx) error {
		at := ts(now())
		if err := s.updateOneAuthRow(tx, "update auth_identities set must_change_password=?,updated_at=? where id=? and kind=? and status=?", boolInt(mustChange), at, id, model.AuthIdentityKindAdmin, model.StatusActive); err != nil {
			return err
		}
		return s.updateOneAuthRow(tx, "update auth_credentials set secret_hash=?,failed_attempts=0,locked_until=null,status=?,updated_at=? where identity_id=? and type=? and status!=?", hash, model.StatusActive, at, id, model.AuthCredentialTypePassword, model.StatusDeleted)
	})
}

func (s *SQLStore) adminSessionIDs(id, keep util.UUID) ([]util.UUID, error) {
	rows, err := s.authQuery(`select id from auth_sessions where identity_id=? and status!=?`, id, model.StatusDeleted)
	if err != nil {
		return nil, err
	}
	var ids []util.UUID
	for rows.Next() {
		var sid util.UUID
		if err = rows.Scan(&sid); err != nil {
			rows.Close()
			return nil, err
		}
		if sid != keep {
			ids = append(ids, sid)
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}
	return ids, nil
}
