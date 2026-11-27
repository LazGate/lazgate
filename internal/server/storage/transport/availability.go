package transport

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"laz/internal/server/common/availability"
)

func (s *Store) LoadAvailability(ctx context.Context) (availability.Document, error) {
	var raw string
	var d availability.Document
	err := s.queryRow(ctx, "select payload from server_availability where id=1").Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return d, nil
	}
	if err != nil {
		return d, err
	}
	err = json.Unmarshal([]byte(raw), &d)
	return d, err
}
func (s *Store) SaveAvailability(ctx context.Context, d availability.Document) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = s.exec(ctx, "insert into server_availability(id,payload) values(1,?) on conflict(id) do update set payload=excluded.payload", string(raw))
	return err
}
