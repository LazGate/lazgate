package store

import (
	"bytes"
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"

	"laz/internal/common/persistence"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// Stay below even SQLite's legacy 999-variable limit.
const onlineBatchParameters = 900

func (s *SQLStore) UpsertNodeOnlineConnections(nodeInstanceID util.UUID, connections []model.NodeOnlineConnection) error {
	receivedAtMS := time.Now().UnixMilli()
	var queries []string
	for offset := 0; offset < len(connections); offset += onlineBatchParameters / 7 {
		queries = append(queries, onlineInsertSQL(min(onlineBatchParameters/7, len(connections)-offset)))
	}
	prepared, cleanup, err := s.prepareTelemetry(queries)
	if err != nil {
		return err
	}
	defer cleanup()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize replacements before reading existing identities, including empty snapshots.
	if err = s.lockOnlineSnapshot(tx, nodeInstanceID); err != nil {
		return err
	}
	existing, err := s.onlineNativeIDs(tx, nodeInstanceID)
	if err != nil {
		return err
	}
	owners, err := s.onlineConnectionOwners(tx, nodeInstanceID, connections)
	if err != nil {
		return err
	}
	activity := make(map[util.UUID]int64)
	values := make([]string, 0, onlineBatchParameters/7)
	args := make([]any, 0, onlineBatchParameters)
	for index, item := range connections {
		if userID, ok := owners[item.ConnectionID]; ok && !item.LastSeenAt.IsZero() {
			last := item.LastSeenAt.UnixMilli()
			if previous, exists := activity[userID]; !exists || last > previous {
				activity[userID] = last
			}
		}
		first := item.FirstSeenAt
		delete(existing, item.NativeAuthID)
		if first.IsZero() {
			first = item.LastSeenAt
		}
		var connectionID any
		if !item.ConnectionID.IsZero() {
			connectionID = item.ConnectionID
		}
		values = append(values, "(?,?,?,?,?,?,?)")
		args = append(args, nodeInstanceID, item.NativeAuthID, connectionID, item.Count, ts(first), ts(item.LastSeenAt), receivedAtMS)
		if len(values) == onlineBatchParameters/7 || index == len(connections)-1 {
			if _, err = tx.Stmt(prepared[onlineInsertSQL(len(values))]).Exec(s.sqlArgs(args...)...); err != nil {
				return err
			}
			values, args = values[:0], args[:0]
		}
	}
	// Only identities absent from this snapshot end their current lifetime.
	missing := make([]string, 0, len(existing))
	for native := range existing {
		missing = append(missing, native)
	}
	sort.Strings(missing)
	for offset := 0; offset < len(missing); offset += onlineBatchParameters - 1 {
		batch := missing[offset:min(offset+onlineBatchParameters-1, len(missing))]
		marks := make([]string, len(batch))
		args := []any{nodeInstanceID}
		for i, native := range batch {
			marks[i] = "?"
			args = append(args, native)
		}
		if _, err = tx.Exec(s.rebind(`delete from node_online_connections where node_instance_id = ? and native_auth_id in (`+strings.Join(marks, ",")+`)`), s.sqlArgs(args...)...); err != nil {
			return err
		}
	}
	if err = s.upsertOnlineActivity(tx, activity); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) lockOnlineSnapshot(tx *sql.Tx, instance util.UUID) error {
	if s.dialect == persistence.DialectPostgres {
		_, err := tx.Exec(s.rebind(`select id from node_instances where id = ? for update`), s.sqlArgs(instance)...)
		return err
	}
	// Acquire SQLite's writer lock before the first read, without changing rows.
	// Updating a parent key, even to itself, scans referencing traffic history.
	_, err := tx.Exec(`update node_online_connections set count = count where 1 = 0`)
	return err
}

func (s *SQLStore) onlineNativeIDs(tx *sql.Tx, instance util.UUID) (map[string]struct{}, error) {
	rows, err := tx.Query(s.rebind(`select native_auth_id from node_online_connections where node_instance_id = ?`), s.sqlArgs(instance)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string]struct{})
	for rows.Next() {
		var native string
		if err := rows.Scan(&native); err != nil {
			return nil, err
		}
		result[native] = struct{}{}
	}
	return result, rows.Err()
}

func (s *SQLStore) onlineConnectionOwners(tx *sql.Tx, instance util.UUID, connections []model.NodeOnlineConnection) (map[util.UUID]util.UUID, error) {
	seenNative := make(map[string]bool, len(connections))
	seenID := make(map[util.UUID]bool, len(connections))
	ids := make([]util.UUID, 0, len(connections))
	for _, item := range connections {
		if item.NativeAuthID == "" || item.Count <= 0 || seenNative[item.NativeAuthID] {
			return nil, fmt.Errorf("invalid or duplicate online identity or count")
		}
		seenNative[item.NativeAuthID] = true
		if !item.ConnectionID.IsZero() && !seenID[item.ConnectionID] {
			seenID[item.ConnectionID] = true
			ids = append(ids, item.ConnectionID)
		}
	}
	owners := make(map[util.UUID]util.UUID, len(ids))
	for offset := 0; offset < len(ids); offset += onlineBatchParameters - 1 {
		batch := ids[offset:min(offset+onlineBatchParameters-1, len(ids))]
		args := []any{instance}
		marks := make([]string, len(batch))
		for i, id := range batch {
			marks[i] = "?"
			args = append(args, id)
		}
		rows, err := tx.Query(s.rebind(`select c.id, c.user_id from connections c join node_instances i on i.node_id = c.node_id where i.id = ? and c.id in (`+strings.Join(marks, ",")+`)`), s.sqlArgs(args...)...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id, user util.UUID
			if err := rows.Scan(&id, &user); err != nil {
				rows.Close()
				return nil, err
			}
			owners[id] = user
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
		for _, id := range batch {
			if _, ok := owners[id]; !ok {
				return nil, fmt.Errorf("connection %s does not belong to node instance %s", id, instance)
			}
		}
	}
	return owners, nil
}

func (s *SQLStore) upsertOnlineActivity(tx *sql.Tx, activity map[util.UUID]int64) error {
	// Consistent user order also avoids conflicting lock orders across nodes.
	users := make([]util.UUID, 0, len(activity))
	for user := range activity {
		users = append(users, user)
	}
	sort.Slice(users, func(i, j int) bool { return bytes.Compare(users[i][:], users[j][:]) < 0 })
	for offset := 0; offset < len(users); offset += onlineBatchParameters / 2 {
		batch := users[offset:min(offset+onlineBatchParameters/2, len(users))]
		values := make([]string, len(batch))
		args := make([]any, 0, 2*len(batch))
		for i, user := range batch {
			values[i] = "(?,?)"
			args = append(args, user, activity[user])
		}
		if _, err := tx.Exec(s.rebind(`insert into user_activity(user_id, last_seen_ms) values `+strings.Join(values, ",")+` on conflict(user_id) do update set last_seen_ms = case when excluded.last_seen_ms > user_activity.last_seen_ms then excluded.last_seen_ms else user_activity.last_seen_ms end`), s.sqlArgs(args...)...); err != nil {
			return err
		}
	}
	return nil
}
