package transport

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"laz/internal/common/persistence"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
)

// Only admission and explicit continuation call this method. Queue redelivery,
// checkpoint edits and worker recovery cannot replace a user's original request.
func (s *Store) recordConfiguration(ctx context.Context, tx *sql.Tx, id util.UUID, m queue.Message) error {
	var kind, name string
	var node util.UUID
	if err := s.queryRowTx(ctx, tx, s.bind("select kind,node_name,node_id from server_operations where id=?"), id).Scan(&kind, &name, &node); err != nil {
		return err
	}
	view, err := operations.ConfigurationForMessage(kind, name, m)
	if err != nil || view == nil {
		return err
	}
	view.NodeID = node
	if err := view.ResolveReferences(ctx, s.configurationStore); err != nil {
		return err
	}
	if strings.HasPrefix(kind, "cascade.") || strings.HasSuffix(kind, ".update") {
		var prior string
		err = s.queryRowTx(ctx, tx, s.bind(`select c.configuration from server_operation_attempts a join server_operation_configurations c on c.attempt_id=a.id where a.operation_id=? order by a.number limit 1`), id).Scan(&prior)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
		if prior != "" {
			var previous operations.Configuration
			if err = json.Unmarshal([]byte(prior), &previous); err != nil {
				return err
			}
			view.Before = previous.Before
		}
	}
	raw, err := json.Marshal(view)
	if err != nil {
		return err
	}
	if s.box == nil {
		attempt := util.New()
		if _, err = s.execTx(ctx, tx, s.bind(`insert into server_operation_attempts(id,operation_id,number,initiator,started_at_ms,step) select ?,id,1,initiator,started_at_ms,? from server_operations where id=?`), attempt, m.Type, id); err != nil {
			return err
		}
		if _, err = s.execTx(ctx, tx, s.bind("insert into server_operation_attempt_messages(message_id,attempt_id) values(?,?)"), m.ID, attempt); err != nil {
			return err
		}
		_, err = s.execTx(ctx, tx, s.bind("insert into server_operation_configurations(attempt_id,version,configuration) values(?,1,?)"), attempt, string(raw))
		return err
	}
	_, err = s.execTx(ctx, tx, s.bind(`insert into server_operation_configurations(attempt_id,version,configuration)
 select attempt_id,1,? from server_operation_checkpoints where operation_id=? on conflict(attempt_id) do nothing`), string(raw), id)
	if err != nil {
		return err
	}
	// QueueBootstrap freezes the normalized executor seed alongside the original
	// admission. Only this first queued message can populate the effective input.
	if strings.HasSuffix(m.Type, ".install.bootstrap") {
		_, err = s.execTx(ctx, tx, s.bind(`update server_operation_configurations set effective=? where effective is null and attempt_id in (select id from server_operation_attempts where operation_id=? and number=1 and step='install.bootstrap')`), string(raw), id)
	}
	return err
}

func (s *Store) mergeConfigurationEvidence(ctx context.Context, tx *sql.Tx, message util.UUID, evidence map[string]any) error {
	if len(evidence) == 0 {
		return nil
	}
	var attempt util.UUID
	err := s.queryRowTx(ctx, tx, s.bind("select attempt_id from server_operation_attempt_messages where message_id=?"), message).Scan(&attempt)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	return s.mergeAttemptEvidence(ctx, tx, attempt, evidence)
}
func (s *Store) mergeAttemptEvidence(ctx context.Context, tx *sql.Tx, attempt util.UUID, evidence map[string]any) error {
	query := "select confirmed from server_operation_configurations where attempt_id=?"
	if s.dialect == persistence.DialectPostgres {
		query += " for update"
	}
	var current string
	err := s.queryRowTx(ctx, tx, s.bind(query), attempt).Scan(&current)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	facts := map[string]any{}
	if err = json.Unmarshal([]byte(current), &facts); err != nil {
		return err
	}
	for k, v := range evidence {
		facts[k] = v
	}
	raw, err := json.Marshal(facts)
	if err != nil {
		return err
	}
	_, err = s.execTx(ctx, tx, s.bind("update server_operation_configurations set confirmed=? where attempt_id=?"), string(raw), attempt)
	return err
}

func (s *Store) SetConfigurationStore(st operations.ConfigurationStore) { s.configurationStore = st }

func (s *Store) linkConfigurationSource(ctx context.Context, tx *sql.Tx, source, id util.UUID) error {
	rows, err := s.queryTx(ctx, tx, s.bind(`select c.confirmed from server_operation_configurations c join server_operation_attempts a on a.id=c.attempt_id where a.operation_id=? order by a.number`), source)
	if err != nil {
		return err
	}
	defer rows.Close()
	var known json.RawMessage
	for rows.Next() {
		var raw string
		if err = rows.Scan(&raw); err != nil {
			return err
		}
		var facts map[string]json.RawMessage
		if err = json.Unmarshal([]byte(raw), &facts); err != nil {
			return err
		}
		for _, field := range []string{"installed", "applied", "restored"} {
			if value := facts[field]; value != nil {
				known = value
			}
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	if err = rows.Close(); err != nil {
		return err
	}
	var attempt util.UUID
	var raw string
	err = s.queryRowTx(ctx, tx, s.bind(`select c.attempt_id,c.configuration from server_operation_configurations c join server_operation_attempts a on a.id=c.attempt_id where a.operation_id=? and a.number=1`), id).Scan(&attempt, &raw)
	if err == sql.ErrNoRows {
		return nil
	}
	if err != nil {
		return err
	}
	if len(known) > 0 {
		var v operations.Configuration
		if err = json.Unmarshal([]byte(raw), &v); err != nil {
			return err
		}
		if v.Cleanup != nil {
			v.Cleanup["previously_confirmed"] = known
		} else if v.Before != nil {
			v.Before["previously_confirmed"] = known
		}
		data, e := json.Marshal(v)
		if e != nil {
			return e
		}
		raw = string(data)
	}
	_, err = s.execTx(ctx, tx, s.bind("update server_operation_configurations set configuration=?,source_operation_id=? where attempt_id=?"), raw, source, attempt)
	return err
}
