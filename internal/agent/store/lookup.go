package store

import (
	"context"
	"laz/internal/common/util"
)

// Missing native IDs are omitted, never synthesized into connection UUIDs.
func (s *DB) GetConnectionIDsByNativeAuthIDs(ctx context.Context, nativeIDs []string) (map[string]util.UUID, error) {
	out := make(map[string]util.UUID)
	seen := make(map[string]bool, len(nativeIDs))
	args := make([]any, 0, len(nativeIDs))
	for _, id := range nativeIDs {
		if !seen[id] {
			seen[id] = true
			args = append(args, id)
		}
	}
	for offset := 0; offset < len(args); offset += batchVariables {
		marks, batch := boundedIN(args[offset:min(offset+batchVariables, len(args))])
		rows, err := s.query(ctx, "select native_auth_id,connection_id from auth_users where native_auth_id in ("+marks+")", batch...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var native string
			var id util.UUID
			if err = rows.Scan(&native, strictUUID{&id}); err != nil {
				rows.Close()
				return nil, err
			}
			out[native] = id
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}
