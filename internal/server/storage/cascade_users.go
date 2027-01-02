package store

import (
	"context"
	"database/sql"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

func (s *SQLStore) ListSystemUserIDs() []util.UUID {
	rows, err := s.db.Query(`select id from users where "system_user"=1`)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var ids []util.UUID
	for rows.Next() {
		var id util.UUID
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	return ids
}
func (s *SecureStore) ListSystemUserIDs() []util.UUID {
	return s.inner.ListSystemUserIDs()
}

func (s *SQLStore) EnsureCascadeUser(ctx context.Context, id util.UUID) (model.User, error) {
	if id.IsZero() {
		return model.User{}, errors.New("missing system user ID")
	}
	_, err := s.db.ExecContext(ctx, s.rebind(`insert into users(id,username,display_name,status,created_at,updated_at,"system_user") values(?,?,?,'active',?,?,1) on conflict(id) do nothing`), s.sqlArgs(id, "cascade-"+id.String(), "Cascade "+id.String()[:8], ts(now()), ts(now()))...)
	if err != nil {
		return model.User{}, err
	}
	u, err := s.GetUser(id)
	if err == nil && (!u.System || u.Status != model.UserStatusActive) {
		err = storageerrors.ErrConflict
	}
	return u, err
}
func (s *SecureStore) EnsureCascadeUser(ctx context.Context, id util.UUID) (model.User, error) {
	return s.inner.EnsureCascadeUser(ctx, id)
}

// Preserve ownership of historical transit traffic after the last link is gone.
func (s *SQLStore) RetireCascadeUser(ctx context.Context, id util.UUID) error {
	return s.retireCascadeUser(ctx, s.db, id)
}
func (s *SQLStore) retireCascadeUser(ctx context.Context, q interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, id util.UUID) error {
	_, err := q.ExecContext(ctx, s.rebind(`update users set status='deleted',updated_at=? where id=? and "system_user"=1 and not exists(select 1 from cascade_links where user_id=?) and not exists(select 1 from connections where user_id=? and desired_status<>'deleted')`), s.sqlArgs(ts(now()), id, id, id)...)
	return err
}
func (s *SecureStore) RetireCascadeUser(ctx context.Context, id util.UUID) error {
	return s.inner.RetireCascadeUser(ctx, id)
}

func (s *SQLStore) RotateCascadeCredential(ctx context.Context, linkID, previous, next util.UUID) error {
	r, err := s.db.ExecContext(ctx, s.rebind(`update cascade_links set connection_id=? where id=? and (connection_id=? or connection_id=?)`), s.sqlArgs(next, linkID, previous, next)...)
	if err != nil {
		return err
	}
	n, err := r.RowsAffected()
	if err == nil && n != 1 {
		return storageerrors.ErrConflict
	}
	return err
}
func (s *SecureStore) RotateCascadeCredential(ctx context.Context, id, old, next util.UUID) error {
	return s.inner.RotateCascadeCredential(ctx, id, old, next)
}
