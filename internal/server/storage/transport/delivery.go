package transport

import (
	"context"
	"database/sql"
	"errors"

	"laz/internal/common/persistence"
	"laz/internal/server/common/model"
)

// One transaction per event keeps competing consumers out until flush and commit.
func (s *Store) DeliverPending(ctx context.Context, topic string, limit int, send func(model.Event) error) error {
	for i := 0; i < limit; i++ {
		delivered, err := s.deliverOne(ctx, topic, send)
		if err != nil {
			return err
		}
		if !delivered {
			return nil
		}
	}
	return nil
}
func (s *Store) deliverOne(ctx context.Context, topic string, send func(model.Event) error) (bool, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	if s.dialect == persistence.DialectSQLite {
		if _, err := s.execTx(ctx, tx, `update server_events set status=status where id is null`); err != nil {
			return false, err
		}
	}
	query := `select id,topic,status,type,entity_type,entity_id,actor,message,payload_json,created_at_ms,delivered_at_ms,expires_at_ms from server_events where topic=? and status=? and (expires_at_ms is null or expires_at_ms>?) order by created_at_ms,id limit 1`
	if s.dialect == persistence.DialectPostgres {
		query += ` for update skip locked`
	}
	event, err := scanEvent(s.queryRowTx(ctx, tx, s.bind(query), topic, model.EventPending, nowMS()))
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := send(event); err != nil {
		return false, err
	}
	if _, err := s.execTx(ctx, tx, s.bind(`update server_events set status=?,delivered_at_ms=? where id=? and status=?`), model.EventDelivered, nowMS(), event.ID, model.EventPending); err != nil {
		return false, err
	}
	return true, tx.Commit()
}
