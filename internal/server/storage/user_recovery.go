package store

import (
	"database/sql"
	"laz/internal/common/digest"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

func (s *SQLStore) RecoverUserPassword(session model.AuthSession, used, next digest.SHA256, passwordHash string) (model.AuthSession, error) {
	id := session.IdentityID
	ids, err := s.sessionIDsByIdentity(id, util.UUID{})
	if err != nil {
		return model.AuthSession{}, err
	}
	return s.createAuthSession(session, ids, func(tx *sql.Tx) error {
		at := ts(now())
		if err := s.updateOneAuthRow(tx, "update auth_recovery_codes set status=?,used_at=?,updated_at=? where identity_id=? and code_hash=? and status=?", model.StatusDeleted, at, at, id, used, model.StatusActive); err != nil {
			return err
		}
		if err := s.updateOneAuthRow(tx, "update auth_credentials set secret_hash=?,failed_attempts=0,locked_until=null,updated_at=? where identity_id=? and type=? and status=?", passwordHash, at, id, model.AuthCredentialTypePassword, model.StatusActive); err != nil {
			return err
		}
		return s.replaceRecoveryCode(tx, id, next)
	})
}

func (s *SQLStore) IssueRecoveryCode(id util.UUID, next digest.SHA256) error {
	ids, err := s.sessionIDsByIdentity(id, util.UUID{})
	if err != nil {
		return err
	}
	return s.changeWithRevocation(ids, func(tx *sql.Tx) error { return s.replaceRecoveryCode(tx, id, next) })
}

func (s *SQLStore) replaceRecoveryCode(tx *sql.Tx, id util.UUID, hash digest.SHA256) error {
	at := ts(now())
	if _, err := tx.Exec(s.rebind("update auth_recovery_codes set status=?,updated_at=? where identity_id=? and status=?"), s.sqlArgs(model.StatusDeleted, at, id, model.StatusActive)...); err != nil {
		return err
	}
	_, err := tx.Exec(s.rebind("insert into auth_recovery_codes(id,identity_id,code_hash,status,created_at,updated_at) values(?,?,?,?,?,?)"), s.sqlArgs(util.New(), id, hash, model.StatusActive, at, at)...)
	return err
}

// The active-credential unique index prevents a second setup from replacing
// an existing password, including when two first-time requests overlap.
func (s *SQLStore) SetInitialUserPassword(session model.AuthSession, passwordHash string, code digest.SHA256) (model.AuthSession, error) {
	id := session.IdentityID
	return s.createAuthSession(session, nil, func(tx *sql.Tx) error {
		at := ts(now())
		_, err := tx.Exec(s.rebind("insert into auth_credentials(id,identity_id,type,secret_hash,status,created_at,updated_at) values(?,?,?,?,?,?,?)"), s.sqlArgs(util.New(), id, model.AuthCredentialTypePassword, passwordHash, model.StatusActive, at, at)...)
		if err != nil {
			return err
		}
		return s.replaceRecoveryCode(tx, id, code)
	})
}

func (s *SQLStore) updateOneAuthRow(tx *sql.Tx, query string, args ...any) error {
	result, err := tx.Exec(s.rebind(query), s.sqlArgs(args...)...)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err == nil && count != 1 {
		return storageerrors.ErrNotFound
	}
	return err
}
