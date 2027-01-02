package store

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"sort"
	"strings"
)

func (s *SQLStore) UpsertNodeRuntime(v model.NodeRuntime) error {
	if v.AgentInstallationID.IsZero() || v.NodeInstanceID.IsZero() {
		return storageerrors.ErrNotFound
	}
	if v.HeartbeatIntervalSeconds < 5 || v.HeartbeatIntervalSeconds > 3600 {
		v.HeartbeatIntervalSeconds = 20
	}
	if v.CollectionIntervalSeconds < 5 || v.CollectionIntervalSeconds > 3600 {
		v.CollectionIntervalSeconds = 30
	}
	if v.UpdatedAt.IsZero() {
		v.UpdatedAt = now()
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := s.updateNodeStatusInterval(tx, v); err != nil {
		return err
	}
	_, err = tx.Exec(s.rebind(`insert into node_runtime(agent_installation_id, node_instance_id, agent_status, last_heartbeat_at, agent_version, protocol_version, service_status, recent_message, updated_at, heartbeat_interval_seconds, collection_interval_seconds, certificate_expires_at, certificate_failed) values(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) on conflict(agent_installation_id) do update set node_instance_id = excluded.node_instance_id, agent_status = excluded.agent_status, last_heartbeat_at = excluded.last_heartbeat_at, agent_version = excluded.agent_version, protocol_version = excluded.protocol_version, service_status = excluded.service_status, recent_message = excluded.recent_message, updated_at = excluded.updated_at, heartbeat_interval_seconds = excluded.heartbeat_interval_seconds, collection_interval_seconds=excluded.collection_interval_seconds,certificate_expires_at=excluded.certificate_expires_at,certificate_failed=excluded.certificate_failed`), s.sqlArgs(v.AgentInstallationID, v.NodeInstanceID, v.AgentStatus, tsOrNil(v.LastHeartbeatAt), v.AgentVersion, v.ProtocolVersion, v.ServiceStatus, v.RecentMessage, ts(v.UpdatedAt), v.HeartbeatIntervalSeconds, v.CollectionIntervalSeconds, v.CertificateExpiresAt, v.CertificateCollectionFailed)...)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *SQLStore) updateNodeStatusInterval(tx *sql.Tx, v model.NodeRuntime) error {
	var currentStatus string
	var currentID util.UUID
	var heartbeat sql.NullString
	var interval sql.NullInt64
	err := tx.QueryRow(s.rebind(`select i.id, i.status, r.last_heartbeat_at, r.heartbeat_interval_seconds from node_status_intervals i left join node_runtime r on r.agent_installation_id = i.agent_installation_id where i.agent_installation_id = ? and i.ended_at_ms is null order by i.started_at_ms desc limit 1`), s.sqlArgs(v.AgentInstallationID)...).Scan(&currentID, &currentStatus, &heartbeat, &interval)
	if err != nil && err != sql.ErrNoRows {
		return err
	}
	atMS := v.UpdatedAt.UnixMilli()
	gapStartMS := atMS
	if currentStatus == "online" && heartbeat.Valid && !v.LastHeartbeatAt.IsZero() {
		last := parseTS(heartbeat.String)
		if !last.IsZero() && v.LastHeartbeatAt.After(last.Add((model.NodeRuntime{HeartbeatIntervalSeconds: int(interval.Int64)}).HeartbeatFreshness())) {
			gapStartMS = last.Add((model.NodeRuntime{HeartbeatIntervalSeconds: int(interval.Int64)}).HeartbeatFreshness()).UnixMilli()
			atMS = v.LastHeartbeatAt.UnixMilli()
		}
	}
	if err == nil && currentStatus == v.AgentStatus && gapStartMS >= atMS {
		return nil
	}
	if err == nil {
		if _, err = tx.Exec(s.rebind(`update node_status_intervals set ended_at_ms = ? where id = ?`), s.sqlArgs(gapStartMS, currentID)...); err != nil {
			return err
		}
	}
	if gapStartMS < atMS {
		if _, err = tx.Exec(s.rebind(`insert into node_status_intervals(id, agent_installation_id, node_instance_id, status, started_at_ms, ended_at_ms) values(?, ?, ?, 'offline', ?, ?)`), s.sqlArgs(NewID("nsi"), v.AgentInstallationID, v.NodeInstanceID, gapStartMS, atMS)...); err != nil {
			return err
		}
	}
	_, err = tx.Exec(s.rebind(`insert into node_status_intervals(id, agent_installation_id, node_instance_id, status, started_at_ms, ended_at_ms) values(?, ?, ?, ?, ?, null)`), s.sqlArgs(NewID("nsi"), v.AgentInstallationID, v.NodeInstanceID, v.AgentStatus, atMS)...)
	return err
}

const nodeRuntimeSelect = `select agent_installation_id, node_instance_id, agent_status, last_heartbeat_at, agent_version, protocol_version, service_status, recent_message, updated_at, heartbeat_interval_seconds, collection_interval_seconds, certificate_expires_at, certificate_failed from node_runtime`

func (s *SQLStore) GetNodeRuntime(agentInstallationID util.UUID) (model.NodeRuntime, error) {
	return scanNodeRuntime(s.queryRow(nodeRuntimeSelect+` where agent_installation_id = ?`, agentInstallationID))
}

func (s *SQLStore) ListNodeRuntimes() []model.NodeRuntime {
	items, _ := s.ListNodeRuntimesChecked()
	return items
}

func (s *SQLStore) ListNodeRuntimesChecked() ([]model.NodeRuntime, error) {
	rows, err := s.query(nodeRuntimeSelect + ` order by updated_at desc`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.NodeRuntime
	for rows.Next() {
		v, err := scanNodeRuntime(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *SQLStore) ListNodeOnlineConnections(nodeInstanceID util.UUID) []model.NodeOnlineConnection {
	return s.listNodeOnlineConnections(` and node_instance_id = ? order by connection_id`, nodeInstanceID)
}

func (s *SQLStore) ListAllNodeOnlineConnections() []model.NodeOnlineConnection {
	return s.listNodeOnlineConnections(` order by node_instance_id, connection_id`)
}

func (s *SQLStore) listNodeOnlineConnections(suffix string, args ...any) []model.NodeOnlineConnection {
	rows, err := s.query(`select node_instance_id, native_auth_id, connection_id, count, first_seen_at, last_seen_at from node_online_connections where not exists(select 1 from connections c join users u on u.id=c.user_id where c.id=node_online_connections.connection_id and u."system_user"=1)`+suffix, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []model.NodeOnlineConnection
	for rows.Next() {
		var v model.NodeOnlineConnection
		var first, last string
		if err := rows.Scan(&v.NodeInstanceID, &v.NativeAuthID, &v.ConnectionID, &v.Count, &first, &last); err == nil {
			v.FirstSeenAt, v.LastSeenAt = parseTS(first), parseTS(last)
			out = append(out, v)
		}
	}
	return out
}

func (s *SQLStore) ApplyUsageRecords(requestID util.UUID, nodeInstanceID util.UUID, records []model.UsageRecord) ([]model.ConnectionUsageTotal, bool, error) {
	if requestID.IsZero() || nodeInstanceID.IsZero() || len(records) == 0 {
		return nil, false, errors.New("usage request_id, node instance and records are required")
	}
	receivedAtMS := now().UnixMilli()
	const insertBatchSize = 500
	var queries []string
	for offset := 0; offset < len(records); offset += insertBatchSize {
		count := min(insertBatchSize, len(records)-offset)
		queries = append(queries, usageInsertSQL(count), usageTotalsSQL(count))
	}
	prepared, cleanup, err := s.prepareTelemetry(queries)
	if err != nil {
		return nil, false, err
	}
	defer cleanup()
	tx, err := s.db.Begin()
	if err != nil {
		return nil, false, err
	}
	defer tx.Rollback()
	// Serialize duplicate checks and traffic accounting for a logical node, including
	// reconnects and replacement instances. This write locks in both SQL dialects.
	locked, err := tx.Exec(s.rebind(`update nodes set id = id where id = (select node_id from node_instances where id = ?)`), s.sqlArgs(nodeInstanceID)...)
	if err != nil {
		return nil, false, err
	}
	if affected, err := locked.RowsAffected(); err != nil || affected != 1 {
		return nil, false, storageerrors.ErrNotFound
	}
	var exists int
	err = tx.QueryRow(s.rebind(`select 1 from usage_records where node_instance_id = ? and request_id = ? limit 1`), s.sqlArgs(nodeInstanceID, requestID)...).Scan(&exists)
	if err == nil {
		// Repeats still validate every incoming connection, even after partial cleanup.
		totals, err := s.usageTotalsForConnections(context.Background(), tx, nodeInstanceID, records)
		if err != nil {
			return nil, false, err
		}
		return totals, true, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, false, err
	}
	args, marks, err := usageConnectionArgs(nodeInstanceID, records)
	if err != nil {
		return nil, false, err
	}
	var owned int
	if err := tx.QueryRow(s.rebind(`select count(*) from connections c join node_instances i on i.node_id=c.node_id where i.id=? and c.id in (`+marks+`)`), s.sqlArgs(args...)...).Scan(&owned); err != nil {
		return nil, false, err
	}
	if owned != len(records) {
		return nil, false, errors.New("usage connection does not belong to node instance")
	}
	totals := make([]model.ConnectionUsageTotal, 0, len(records))
	// Bound SQL parameters for both dialects, keeping every chunk in this
	// report's transaction. Normal agent reports contain at most 100 records.
	for offset := 0; offset < len(records); offset += insertBatchSize {
		batch := records[offset:min(offset+insertBatchSize, len(records))]
		rawArgs := make([]any, 0, len(batch)*8)
		totalArgs := make([]any, 0, len(batch)*4)
		for _, record := range batch {
			rawArgs = append(rawArgs, requestID, record.ConnectionID, nodeInstanceID, record.FromMS, record.ToMS, receivedAtMS, record.TXBytes, record.RXBytes)
			totalArgs = append(totalArgs, record.ConnectionID, record.TXBytes, record.RXBytes, receivedAtMS)
		}
		if _, err = tx.Stmt(prepared[usageInsertSQL(len(batch))]).Exec(s.sqlArgs(rawArgs...)...); err != nil {
			return nil, false, err
		}
		rows, err := tx.Stmt(prepared[usageTotalsSQL(len(batch))]).Query(s.sqlArgs(totalArgs...)...)
		if err != nil {
			return nil, false, err
		}
		for rows.Next() {
			var total model.ConnectionUsageTotal
			if err := rows.Scan(&total.ConnectionID, &total.TXBytes, &total.RXBytes, &total.UpdatedAtMS); err != nil {
				rows.Close()
				return nil, false, err
			}
			totals = append(totals, total)
		}
		err = rows.Err()
		closeErr := rows.Close()
		if err != nil || closeErr != nil {
			return nil, false, errors.Join(err, closeErr)
		}
	}
	if len(totals) != len(records) {
		return nil, false, errors.New("incomplete usage totals")
	}
	sort.Slice(totals, func(i, j int) bool { return bytes.Compare(totals[i].ConnectionID[:], totals[j].ConnectionID[:]) < 0 })
	if err := tx.Commit(); err != nil {
		return nil, false, err
	}
	return totals, false, nil
}

func (s *SQLStore) UsageTotalsForConnections(instance util.UUID, records []model.UsageRecord) ([]model.ConnectionUsageTotal, error) {
	tx, err := s.db.BeginTx(context.Background(), &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	return s.usageTotalsForConnections(context.Background(), tx, instance, records)
}

func (s *SecureStore) UsageTotalsForConnections(instance util.UUID, records []model.UsageRecord) ([]model.ConnectionUsageTotal, error) {
	return s.inner.UsageTotalsForConnections(instance, records)
}

func usageConnectionArgs(instance util.UUID, records []model.UsageRecord) ([]any, string, error) {
	if instance.IsZero() || len(records) == 0 {
		return nil, "", errors.New("instance and usage records are required")
	}
	args := []any{instance}
	marks := make([]string, 0, len(records))
	seen := make(map[util.UUID]bool, len(records))
	for _, r := range records {
		if r.ConnectionID.IsZero() || r.RXBytes < 0 || r.TXBytes < 0 || seen[r.ConnectionID] {
			return nil, "", errors.New("invalid or duplicate usage connection")
		}
		seen[r.ConnectionID] = true
		args = append(args, r.ConnectionID)
		marks = append(marks, "?")
	}
	return args, strings.Join(marks, ","), nil
}

func (s *SQLStore) usageTotalsForConnections(ctx context.Context, tx *sql.Tx, instance util.UUID, records []model.UsageRecord) ([]model.ConnectionUsageTotal, error) {
	args, marks, err := usageConnectionArgs(instance, records)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, s.rebind(`select c.id, coalesce(t.tx_bytes,0), coalesce(t.rx_bytes,0), coalesce(t.updated_at_ms,0) from connections c join node_instances i on i.node_id=c.node_id left join connection_usage_totals t on t.connection_id=c.id where i.id=? and c.id in (`+marks+`) order by c.id`), s.sqlArgs(args...)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var totals []model.ConnectionUsageTotal
	for rows.Next() {
		var total model.ConnectionUsageTotal
		if err := rows.Scan(&total.ConnectionID, &total.TXBytes, &total.RXBytes, &total.UpdatedAtMS); err != nil {
			return nil, err
		}
		totals = append(totals, total)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(totals) != len(records) {
		return nil, errors.New("usage connection does not belong to node instance")
	}
	return totals, nil
}

func (s *SQLStore) ListUsageRecords() []model.UsageRecord {
	return s.ListUsageRecordsRange(0, 0, 200000)
}

func (s *SQLStore) ListUsageRecordsRange(fromMS int64, toMS int64, limit int) []model.UsageRecord {
	if limit <= 0 {
		limit = 200000
	}
	query := `select request_id, connection_id, node_instance_id, from_ms, to_ms, tx_bytes, rx_bytes from usage_records`
	args := []any{}
	if fromMS > 0 || toMS > 0 {
		query += ` where to_ms >= ? and from_ms <= ?`
		args = append(args, fromMS, toMS)
	}
	query += ` order by from_ms, request_id, connection_id limit ?`
	args = append(args, limit)
	rows, err := s.query(query, args...)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []model.UsageRecord
	for rows.Next() {
		var v model.UsageRecord
		if err := rows.Scan(&v.RequestID, &v.ConnectionID, &v.NodeInstanceID, &v.FromMS, &v.ToMS, &v.TXBytes, &v.RXBytes); err == nil {
			out = append(out, v)
		}
	}
	return out
}

func (s *SQLStore) ListNodeStatusIntervals(fromMS int64, toMS int64) []model.NodeStatusInterval {
	items, _ := s.listStatusIntervals(`where started_at_ms <= ? and (ended_at_ms is null or ended_at_ms >= ?)`, toMS, fromMS)
	return items
}

func (s *SQLStore) ListInstanceStatusIntervals(instanceID util.UUID, fromMS int64, toMS int64) ([]model.NodeStatusInterval, error) {
	return s.listStatusIntervals(`where node_instance_id = ? and started_at_ms < ? and (ended_at_ms is null or ended_at_ms > ?)`, instanceID, toMS, fromMS)
}

func (s *SQLStore) listStatusIntervals(filter string, args ...any) ([]model.NodeStatusInterval, error) {
	rows, err := s.query(`select id, agent_installation_id, node_instance_id, status, started_at_ms, ended_at_ms, exists(select 1 from vpn_state_intervals v where v.node_instance_id=node_status_intervals.node_instance_id) from node_status_intervals `+filter+` order by started_at_ms`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []model.NodeStatusInterval
	for rows.Next() {
		var v model.NodeStatusInterval
		var ended sql.NullInt64
		if err := rows.Scan(&v.ID, &v.AgentInstallationID, &v.NodeInstanceID, &v.Status, &v.StartedAtMS, &ended, &v.VPNObserved); err != nil {
			return nil, err
		}
		v.EndedAtMS = ended.Int64
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	vpn, err := s.vpnHistory(filter, args...)
	if err != nil {
		return nil, err
	}
	out = overlayVPNHistory(out, vpn)
	sort.Slice(out, func(i int, j int) bool { return out[i].StartedAtMS < out[j].StartedAtMS })
	return out, nil
}

func scanNodeRuntime(row scanner) (model.NodeRuntime, error) {
	var v model.NodeRuntime
	var heartbeat sql.NullString
	var updated string
	err := row.Scan(&v.AgentInstallationID, &v.NodeInstanceID, &v.AgentStatus, &heartbeat, &v.AgentVersion, &v.ProtocolVersion, &v.ServiceStatus, &v.RecentMessage, &updated, &v.HeartbeatIntervalSeconds, &v.CollectionIntervalSeconds, &v.CertificateExpiresAt, &v.CertificateCollectionFailed)
	v.LastHeartbeatAt = parseNullTS(heartbeat)
	v.UpdatedAt = parseTS(updated)
	return v, convertErr(err)
}
