package store

import (
	"database/sql"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func (s *SQLStore) restoreInstallationStreams() error {
	rows, err := s.query(`select id from agent_installations where status=?`, model.StatusActive)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id util.UUID
		if err := rows.Scan(&id); err != nil {
			return err
		}
		if err := s.installationStreams.Activate(id, func() error { return nil }); err != nil {
			return err
		}
	}
	return rows.Err()
}

// DisableAgentInstallation terminates access independently of node removal.
func (s *SQLStore) DisableAgentInstallation(id util.UUID) error {
	return s.installationStreams.Disable([]util.UUID{id}, func() error {
		tx, err := s.db.Begin()
		if err != nil {
			return err
		}
		defer tx.Rollback()
		if err = s.disableInstallationRecords(tx, []util.UUID{id}); err != nil {
			return err
		}
		return tx.Commit()
	})
}

func (s *SQLStore) disableInstallationRecords(tx *sql.Tx, ids []util.UUID) error {
	at := ts(now())
	for _, id := range ids {
		if _, err := tx.Exec(s.rebind(`update agent_installations set status=?,updated_at=? where id=? and status=?`), s.sqlArgs(model.StatusDeleted, at, id, model.StatusActive)...); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLStore) activeInstallationIDs(nodeID util.UUID) ([]util.UUID, error) {
	rows, err := s.query(`select ai.id from agent_installations ai join node_instances ni on ni.id=ai.node_instance_id where ni.node_id=? and ai.status=?`, nodeID, model.StatusActive)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []util.UUID
	for rows.Next() {
		var id util.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}
