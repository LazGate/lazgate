package store

import (
	"database/sql"
	"errors"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/encryption"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

// resolveConnectionGroup serializes name resolution per user on PostgreSQL.
// SQLite already serializes writes. The group and new member commit together.
func (s *SQLStore) resolveConnectionGroup(tx *sql.Tx, connection model.Connection, id util.UUID) (util.UUID, error) {
	if !id.IsZero() {
		var owner util.UUID
		err := tx.QueryRow(s.rebind(`select user_id from connection_groups where id=?`), s.sqlArgs(id)...).Scan(&owner)
		if err != nil {
			return id, convertErr(err)
		}
		if owner != connection.UserID {
			return id, storageerrors.ErrNotFound
		}
		return id, nil
	}
	if _, err := tx.Exec(s.rebind(`update users set updated_at=updated_at where id=?`), s.sqlArgs(connection.UserID)...); err != nil {
		return id, err
	}
	err := tx.QueryRow(s.rebind(`select id from connection_groups where user_id=? and name=? order by created_at,id limit 1`), s.sqlArgs(connection.UserID, connection.Name)...).Scan(&id)
	if !errors.Is(err, sql.ErrNoRows) {
		return id, err
	}
	id = connection.ID
	_, err = tx.Exec(s.rebind(`insert into connection_groups(id,user_id,name,created_at) values(?,?,?,?)`), s.sqlArgs(id, connection.UserID, connection.Name, ts(connection.CreatedAt))...)
	return id, err
}

func (s *SQLStore) ConnectionGroups(userID util.UUID) ([]model.ConnectionGroup, error) {
	rows, err := s.query(`select g.id,g.name,c.id from connection_groups g left join connection_group_members m on m.group_id=g.id left join connections c on c.id=m.connection_id and c.desired_status!='deleted' where g.user_id=? order by g.created_at,g.id,c.created_at,c.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []model.ConnectionGroup{}
	indexes := map[util.UUID]int{}
	for rows.Next() {
		var id, connectionID util.UUID
		var name string
		if err = rows.Scan(&id, &name, &connectionID); err != nil {
			return nil, err
		}
		index, ok := indexes[id]
		if !ok {
			index = len(result)
			indexes[id] = index
			result = append(result, model.ConnectionGroup{ID: id, UserID: userID, Name: name, ConnectionIDs: []util.UUID{}})
		}
		if !connectionID.IsZero() {
			result[index].ConnectionIDs = append(result[index].ConnectionIDs, connectionID)
		}
	}
	return result, rows.Err()
}
func (s *SQLStore) GetConnectionGroup(id util.UUID) (model.ConnectionGroup, error) {
	var g model.ConnectionGroup
	err := s.queryRow(`select id,user_id,name from connection_groups where id=?`, id).Scan(&g.ID, &g.UserID, &g.Name)
	return g, convertErr(err)
}
func (s *SQLStore) GroupConnectionIDs(userID, groupID util.UUID) ([]util.UUID, error) {
	rows, err := s.query(`select c.id from connection_group_members m join connections c on c.id=m.connection_id join connection_groups g on g.id=m.group_id where m.group_id=? and g.user_id=? and c.user_id=? and c.desired_status='active' order by c.created_at,c.id`, groupID, userID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []util.UUID{}
	for rows.Next() {
		var id util.UUID
		if err = rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
func (s *SecureStore) ConnectionGroups(id util.UUID) ([]model.ConnectionGroup, error) {
	return s.inner.ConnectionGroups(id)
}
func (s *SecureStore) GetConnectionGroup(id util.UUID) (model.ConnectionGroup, error) {
	return s.inner.GetConnectionGroup(id)
}
func (s *SecureStore) GroupConnectionIDs(userID, groupID util.UUID) ([]util.UUID, error) {
	return s.inner.GroupConnectionIDs(userID, groupID)
}
func (s *SQLStore) GroupByTokenHash(hash digest.SHA256) (model.ConnectionGroup, error) {
	var g model.ConnectionGroup
	err := s.queryRow(`select g.id,g.user_id,g.name from connection_groups g join connection_group_tokens t on t.group_id=g.id where t.token_hash=?`, hash).Scan(&g.ID, &g.UserID, &g.Name)
	return g, convertErr(err)
}
func (s *SecureStore) GroupByTokenHash(hash digest.SHA256) (model.ConnectionGroup, error) {
	return s.inner.GroupByTokenHash(hash)
}
func (s *SecureStore) ConnectionGroupToken(id util.UUID) (accesstoken.Token, error) {
	var saved string
	err := s.inner.queryRow(`select token_encrypted from connection_group_tokens where group_id=?`, id).Scan(&saved)
	if errors.Is(err, sql.ErrNoRows) {
		raw, e := accesstoken.New()
		if e != nil {
			return accesstoken.Token{}, e
		}
		encrypted := raw.String()
		if e = s.encrypt(&encrypted); e != nil {
			return accesstoken.Token{}, e
		}
		_, err = s.inner.exec(`insert into connection_group_tokens(group_id,token_encrypted,token_hash) values(?,?,?) on conflict(group_id) do nothing`, id, encrypted, raw.Hash())
		if err != nil {
			return accesstoken.Token{}, err
		}
		err = s.inner.queryRow(`select token_encrypted from connection_group_tokens where group_id=?`, id).Scan(&saved)
	}
	if err != nil {
		return accesstoken.Token{}, err
	}
	if err = s.decrypt(&saved); err != nil {
		return accesstoken.Token{}, err
	}
	return accesstoken.Parse(saved)
}
func (s *SQLStore) ConnectionGroupToken(id util.UUID) (accesstoken.Token, error) {
	box := s.tokenBox
	if box == nil {
		var err error
		box, err = encryption.New("")
		if err != nil {
			return accesstoken.Token{}, err
		}
	}
	return (&SecureStore{inner: s, box: box}).ConnectionGroupToken(id)
}
