package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"strings"
)

func (s *SQLStore) replaceUserPolicies(tx *sql.Tx, userID util.UUID, ids []util.UUID) error {
	seen := map[util.UUID]bool{}
	for _, id := range ids {
		var status string
		if err := tx.QueryRow(s.rebind(`select status from policy_tags where id=?`), s.sqlArgs(id)...).Scan(&status); err != nil {
			return convertErr(err)
		}
		if status != string(model.StatusActive) {
			return storageerrors.ErrNotFound
		}
		seen[id] = true
	}
	if _, err := tx.Exec(s.rebind(`delete from user_policy_tags where user_id=?`), s.sqlArgs(userID)...); err != nil {
		return err
	}
	for id := range seen {
		if _, err := tx.Exec(s.rebind(`insert into user_policy_tags(id,user_id,tag_id,created_at) values(?,?,?,?)`), s.sqlArgs(NewID("utag"), userID, id, ts(now()))...); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLStore) CreateUserWithPolicies(u model.User, ids []util.UUID) (model.User, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return u, err
	}
	defer tx.Rollback()
	u.ID = NewID("usr")
	u.Status = model.UserStatusActive
	u.CreatedAt = now()
	u.UpdatedAt = u.CreatedAt
	_, err = tx.Exec(s.rebind(`insert into users(id,username,display_name,status,created_at,updated_at) values(?,?,?,?,?,?)`), s.sqlArgs(u.ID, u.Username, u.DisplayName, u.Status, ts(u.CreatedAt), ts(u.UpdatedAt))...)
	if err != nil {
		return u, err
	}
	if err := s.replaceUserPolicies(tx, u.ID, ids); err != nil {
		return model.User{}, err
	}
	return u, tx.Commit()
}

func (s *SQLStore) SetUserPolicies(userID util.UUID, ids []util.UUID) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec(s.rebind(`update users set updated_at=? where id=? and status!='deleted'`), s.sqlArgs(ts(now()), userID)...)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return storageerrors.ErrNotFound
	}
	if err := s.replaceUserPolicies(tx, userID, ids); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) GetApplicationSettings() (model.ApplicationSettings, error) {
	var raw string
	result := (model.ApplicationSettings{}).WithTelemetryDefaults()
	if err := s.queryRow(`select payload from application_settings where id=1`).Scan(&raw); err != nil {
		return result, convertErr(err)
	}
	err := json.Unmarshal([]byte(raw), &result)
	return result, err
}
func (s *SQLStore) SaveApplicationSettings(value model.ApplicationSettings) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	defaults, _ := json.Marshal((model.ApplicationSettings{}).WithTelemetryDefaults())
	if _, err = tx.Exec(s.rebind(`insert into application_settings(id,payload,revision) values(1,?,1) on conflict(id) do nothing`), string(defaults)); err != nil {
		return err
	}
	if _, err = tx.Exec(`update application_settings set revision=revision where id=1`); err != nil {
		return err
	}
	var previous string
	if err = tx.QueryRow(`select payload from application_settings where id=1`).Scan(&previous); err != nil {
		return err
	}
	old := (model.ApplicationSettings{}).WithTelemetryDefaults()
	if err = json.Unmarshal([]byte(previous), &old); err != nil {
		return err
	}
	delta := 0
	if old.TelemetryRetentionDays != value.TelemetryRetentionDays || old.TelemetryIntervalSeconds != value.TelemetryIntervalSeconds || old.HeartbeatIntervalSeconds != value.HeartbeatIntervalSeconds {
		delta = 1
	}
	if _, err = tx.Exec(s.rebind(`update application_settings set payload=?,revision=revision+? where id=1`), string(raw), delta); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) QueryAuditLogs(q model.AuditQuery) ([]model.AuditLog, error) {
	clauses := []string{"1=1"}
	args := []any{}
	for _, pair := range []struct{ column, value string }{{"actor", q.Actor}, {"action", q.Action}, {"entity_type", q.EntityType}} {
		if pair.value != "" {
			clauses = append(clauses, pair.column+" = ?")
			args = append(args, pair.value)
		}
	}
	if !q.EntityID.IsZero() {
		clauses = append(clauses, "entity_id = ?")
		args = append(args, q.EntityID)
	}
	if !q.From.IsZero() {
		clauses = append(clauses, "created_at >= ?")
		args = append(args, ts(q.From))
	}
	if !q.To.IsZero() {
		clauses = append(clauses, "created_at <= ?")
		args = append(args, ts(q.To))
	}
	if !q.BeforeTime.IsZero() {
		clauses = append(clauses, "(created_at < ? or (created_at = ? and id < ?))")
		args = append(args, ts(q.BeforeTime), ts(q.BeforeTime), q.BeforeID)
	}
	limit := q.Limit
	if limit < 1 || limit > 101 {
		limit = 51
	}
	args = append(args, limit)
	rows, err := s.query(`select id,actor,action,entity_type,entity_id,details,created_at from audit_logs where `+strings.Join(clauses, " and ")+` order by created_at desc,id desc limit ?`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []model.AuditLog{}
	for rows.Next() {
		item, err := scanAuditLog(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *SQLStore) GetAuditLog(id util.UUID) (model.AuditLog, error) {
	return scanAuditLog(s.queryRow(`select id,actor,action,entity_type,entity_id,details,created_at from audit_logs where id=?`, id))
}

func (s *SQLStore) ListPolicyAssignments() ([]model.UserPolicyTag, error) {
	rows, err := s.query(`select id,user_id,tag_id,created_at from user_policy_tags order by tag_id,user_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []model.UserPolicyTag{}
	for rows.Next() {
		item, err := scanUserPolicyTag(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, item)
	}
	return result, rows.Err()
}

func (s *SQLStore) SaveAccessPolicy(tag model.PolicyTag, userIDs []util.UUID) (model.PolicyTag, error) {
	if tag.AllNodes {
		tag.AllowedNodeIDs = []util.UUID{}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return tag, err
	}
	defer tx.Rollback()
	for _, id := range tag.AllowedNodeIDs {
		var status string
		if err := tx.QueryRow(s.rebind(`select status from nodes where id=?`), s.sqlArgs(id)...).Scan(&status); err != nil {
			return tag, convertErr(err)
		}
		if status != "active" && status != "maintenance" {
			return tag, fmt.Errorf("node is not active: %s", id)
		}
	}
	for _, id := range userIDs {
		var status string
		if err := tx.QueryRow(s.rebind(`select status from users where id=?`), s.sqlArgs(id)...).Scan(&status); err != nil {
			return tag, convertErr(err)
		}
		if status == "deleted" {
			return tag, storageerrors.ErrNotFound
		}
	}
	stamp := now()
	tag.UpdatedAt = stamp
	raw, err := json.Marshal(tag.AllowedNodeIDs)
	if err != nil {
		return tag, err
	}
	if tag.ID.IsZero() {
		tag.ID = NewID("tag")
		tag.Slug = tag.ID.String()
		tag.CreatedAt = stamp
		tag.Status = model.StatusActive
		_, err = tx.Exec(s.rebind(`insert into policy_tags(id,slug,name,allowed_node_ids,connection_limit,status,created_at,updated_at,all_nodes) values(?,?,?,?,?,?,?,?,?)`), s.sqlArgs(tag.ID, tag.Slug, tag.Name, string(raw), tag.ConnectionLimit, tag.Status, ts(stamp), ts(stamp), boolInt(tag.AllNodes))...)
	} else {
		result, e := tx.Exec(s.rebind(`update policy_tags set name=?,allowed_node_ids=?,connection_limit=?,updated_at=?,all_nodes=? where id=? and status='active'`), s.sqlArgs(tag.Name, string(raw), tag.ConnectionLimit, ts(stamp), boolInt(tag.AllNodes), tag.ID)...)
		err = e
		if err == nil {
			n, e := result.RowsAffected()
			if e != nil {
				return tag, e
			}
			if n == 0 {
				return tag, storageerrors.ErrNotFound
			}
		}
	}
	if err != nil {
		return tag, err
	}
	if _, err = tx.Exec(s.rebind(`delete from user_policy_tags where tag_id=?`), s.sqlArgs(tag.ID)...); err != nil {
		return tag, err
	}
	for _, id := range userIDs {
		if _, err = tx.Exec(s.rebind(`insert into user_policy_tags(id,user_id,tag_id,created_at) values(?,?,?,?)`), s.sqlArgs(NewID("utag"), id, tag.ID, ts(stamp))...); err != nil {
			return tag, err
		}
	}
	if err = tx.Commit(); err != nil {
		return tag, err
	}
	return tag, nil
}

func (s *SQLStore) DeleteAccessPolicy(id util.UUID) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.Exec(s.rebind(`update policy_tags set status='deleted',updated_at=? where id=? and status='active'`), s.sqlArgs(ts(now()), id)...)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return storageerrors.ErrNotFound
	}
	if _, err = tx.Exec(s.rebind(`delete from user_policy_tags where tag_id=?`), s.sqlArgs(id)...); err != nil {
		return err
	}
	return tx.Commit()
}
