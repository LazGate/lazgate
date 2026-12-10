package transport

import (
	"context"
	"database/sql"
	"laz/internal/common/diagnostics"
	"laz/internal/common/util"
	"laz/internal/server/common/events"
	"laz/internal/server/common/model"
	"laz/internal/server/common/notifications"
	"laz/internal/server/common/storageerrors"
	"time"
)

func (s *Store) notificationChangedTx(ctx context.Context, tx *sql.Tx, recipients []util.UUID) error {
	seen := map[util.UUID]bool{}
	for _, id := range recipients {
		if id.IsZero() || seen[id] {
			continue
		}
		seen[id] = true
		e := model.Event{Topic: events.AdminTopic(id), Type: "notifications.changed", PayloadJSON: "{}"}
		normalizeEvent(&e)
		if _, err := s.execTx(ctx, tx, s.bind(`insert into server_events(id,topic,status,type,entity_type,entity_id,actor,message,payload_json,created_at_ms,delivered_at_ms,expires_at_ms) values(?,?,?,?,?,?,?,?,?,?,?,?)`), e.ID, e.Topic, e.Status, e.Type, e.EntityType, e.EntityID, e.Actor, e.Message, e.PayloadJSON, e.CreatedAtMS, nil, nilMS(e.ExpiresAtMS)); err != nil {
			return err
		}
	}
	return nil
}
func (s *Store) notifyTx(ctx context.Context, tx *sql.Tx, key string, n notifications.Item) error {
	res, err := s.execTx(ctx, tx, s.bind(`insert into admin_notifications(id,source_key,kind,phase,subject,problem_id,node_id,operation_id,created_ms) values(?,?,?,?,?,?,?,?,?) on conflict(source_key) do nothing`), util.New(), key, n.Kind, n.Phase, diagnostics.Text(n.Subject), n.ProblemID, n.NodeID, n.OperationID, nowMS())
	if err != nil {
		return err
	}
	count, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if count > 0 && s.operationRecipients != nil {
		return s.notificationChangedTx(ctx, tx, s.operationRecipients())
	}
	return nil
}
func (s *Store) UnreadNotifications(ctx context.Context, admin util.UUID) (int, error) {
	if admin.IsZero() {
		return 0, storageerrors.ErrNotFound
	}
	var n int
	err := s.queryRow(ctx, s.bind(`select count(*) from admin_notifications n where n.created_ms>=? and (n.recipient_id is null or n.recipient_id=?) and not exists(select 1 from admin_notification_reads r where r.notification_id=n.id and r.admin_id=?)`), time.Now().Add(-notifications.Retention).UnixMilli(), admin, admin).Scan(&n)
	return n, err
}
func (s *Store) ListNotifications(ctx context.Context, admin util.UUID, unread bool, offset int) (notifications.Page, error) {
	p := notifications.Page{Items: []notifications.Item{}}
	if admin.IsZero() {
		return p, storageerrors.ErrNotFound
	}
	cutoff := time.Now().Add(-notifications.Retention).UnixMilli()
	var err error
	if p.Unread, err = s.UnreadNotifications(ctx, admin); err != nil {
		return p, err
	}
	query := `select n.id,n.kind,n.phase,n.subject,n.problem_id,n.node_id,n.operation_id,n.created_ms,case when r.admin_id is null then 0 else 1 end from admin_notifications n left join admin_notification_reads r on r.notification_id=n.id and r.admin_id=? where n.created_ms>=? and (n.recipient_id is null or n.recipient_id=?)`
	if unread {
		query += ` and r.admin_id is null`
	}
	query += ` order by n.created_ms desc,n.id desc limit 51 offset ?`
	rows, err := s.query(ctx, s.bind(query), admin, cutoff, admin, offset)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var n notifications.Item
		var read int
		if err = rows.Scan(&n.ID, &n.Kind, &n.Phase, &n.Subject, &n.ProblemID, &n.NodeID, &n.OperationID, &n.CreatedMS, &read); err != nil {
			return p, err
		}
		n.Read = read == 1
		p.Items = append(p.Items, n)
	}
	if err = rows.Err(); err != nil {
		return p, err
	}
	p.HasMore = len(p.Items) > 50
	if p.HasMore {
		p.Items = p.Items[:50]
	}
	return p, nil
}
func (s *Store) ReadNotifications(ctx context.Context, admin, id util.UUID) error {
	if admin.IsZero() {
		return storageerrors.ErrNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := `insert into admin_notification_reads(admin_id,notification_id) select ?,id from admin_notifications where created_ms>=? and (recipient_id is null or recipient_id=?)`
	args := []any{admin, time.Now().Add(-notifications.Retention).UnixMilli(), admin}
	if !id.IsZero() {
		q += ` and id=?`
		args = append(args, id)
	}
	q += ` on conflict(admin_id,notification_id) do nothing`
	if _, err = s.execTx(ctx, tx, s.bind(q), args...); err != nil {
		return err
	}
	if err = s.notificationChangedTx(ctx, tx, []util.UUID{admin}); err != nil {
		return err
	}
	return tx.Commit()
}
func (s *Store) cleanupNotifications(ctx context.Context, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	q := `select id from admin_notifications where created_ms<? order by created_ms limit 500`
	cutoff := now.Add(-notifications.Retention).UnixMilli()
	if _, err = s.execTx(ctx, tx, s.bind(`delete from admin_notification_reads where notification_id in (`+q+`)`), cutoff); err != nil {
		return err
	}
	res, err := s.execTx(ctx, tx, s.bind(`delete from admin_notifications where id in (`+q+`)`), cutoff)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n > 0 && s.operationRecipients != nil {
		if err = s.notificationChangedTx(ctx, tx, s.operationRecipients()); err != nil {
			return err
		}
	}
	return tx.Commit()
}
