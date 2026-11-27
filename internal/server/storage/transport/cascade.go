package transport

import (
	"context"
	"encoding/json"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
)

// CascadeDraft is internal. HTTP callers must never expose Snapshot to a client.
func (s *Store) CascadeDraft(ctx context.Context, id util.UUID) (operations.CascadeUpdate, error) {
	var p operations.CascadeUpdate
	var raw string
	err := s.queryRow(ctx, s.bind(`select draft from server_operations where id=? and kind='cascade.update'`), id).Scan(&raw)
	if err != nil {
		return p, err
	}
	plain, err := s.box.Decrypt([]byte(raw))
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(plain, &p)
	return p, err
}
