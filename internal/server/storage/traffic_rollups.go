package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/common/util"
	"laz/internal/server/common/calendar"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"math"
	"strings"
	"time"
)

var trafficTables = []string{"traffic_hourly", "traffic_daily", "traffic_monthly"}
var trafficLevels = []string{"hour", "day", "month"}

const trafficBatchSize = 500

const usageAggregationCandidates = `select r.request_id,r.connection_id,c.user_id,r.node_instance_id,r.from_ms,r.rx_bytes,r.tx_bytes from (select request_id,connection_id,node_instance_id,from_ms,rx_bytes,tx_bytes from usage_records where aggregated=false order by received_at_ms,node_instance_id,request_id,connection_id limit ?) r join connections c on c.id=r.connection_id`
const usageRetentionCandidates = `select node_instance_id,request_id,connection_id from usage_records where aggregated=true and received_at_ms<? order by received_at_ms,node_instance_id,request_id,connection_id limit ?`

func (s *SQLStore) InitializeTelemetry(zone string) error {
	var saved string
	err := s.queryRow("select timezone from telemetry_settings where id=1").Scan(&saved)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if saved != "" {
		if zone != "" && zone != saved {
			return fmt.Errorf("installation timezone is immutable: stored %s, configured %s", saved, zone)
		}
		zone = saved
	}
	if zone == "" {
		zone = "UTC"
	}
	if zone == "Local" {
		return errors.New("use an explicit IANA timezone, not Local")
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return err
	}
	if saved == "" {
		if _, err = s.exec("insert into telemetry_settings(id,timezone) values(1,?) on conflict(id) do nothing", zone); err != nil {
			return err
		}
		if err = s.queryRow("select timezone from telemetry_settings where id=1").Scan(&saved); err != nil {
			return err
		}
		if saved != zone {
			return errors.New("installation timezone changed during initialization")
		}
	}
	s.telemetryLocation = loc
	return nil
}
func (s *SQLStore) TelemetryTimezone() string {
	if s.telemetryLocation == nil {
		return "UTC"
	}
	return s.telemetryLocation.String()
}
func (s *SQLStore) trafficLocation() *time.Location {
	if s.telemetryLocation == nil {
		return time.UTC
	}
	return s.telemetryLocation
}
func (s *SecureStore) InitializeTelemetry(zone string) error {
	return s.inner.InitializeTelemetry(zone)
}
func (s *SecureStore) TelemetryTimezone() string { return s.inner.TelemetryTimezone() }

type trafficRollup struct {
	Transit            bool
	User, Instance     util.UUID
	Start, End, RX, TX int64
	Connections        []util.UUID
	Aggregated         bool
}

// Statements belong only to this aggregation transaction; database/sql closes
// them on commit or rollback. Prepare lazily so an idle batch does no extra work.
type trafficAggregation struct {
	store      *SQLStore
	tx         *sql.Tx
	statements map[string]*sql.Stmt
}

func (a *trafficAggregation) prepare(ctx context.Context, query string) (*sql.Stmt, error) {
	if stmt := a.statements[query]; stmt != nil {
		return stmt, nil
	}
	stmt, err := a.tx.PrepareContext(ctx, a.store.rebind(query))
	if err != nil {
		return nil, err
	}
	if a.statements == nil {
		a.statements = make(map[string]*sql.Stmt)
	}
	a.statements[query] = stmt
	return stmt, nil
}

func mergeConnections(a []util.UUID, b []util.UUID) []util.UUID {
	m := map[util.UUID]bool{}
	for _, v := range append(a, b...) {
		m[v] = true
	}
	out := make([]util.UUID, 0, len(m))
	for v := range m {
		out = append(out, v)
	}
	sortUUIDs(out)
	return out
}

// A row already propagated upwards must pass the late delta on as well.
// Deleted old levels are bypassed, never recreated and transferred a second time.
func (a *trafficAggregation) addTrafficBatch(ctx context.Context, level int, deltas []trafficRollup, cutoff int64) error {
	type key struct {
		user, instance util.UUID
		start          int64
	}
	type group struct {
		delta       trafficRollup
		connections map[util.UUID]struct{}
	}
	groups := make([]group, 0, len(deltas))
	positions := make(map[key]int, len(deltas))
	var next []trafficRollup
	for _, delta := range deltas {
		start, end := calendar.CalendarBucket(time.UnixMilli(delta.Start), trafficLevels[level], a.store.trafficLocation())
		if level < 2 && end.UnixMilli() <= cutoff {
			next = append(next, delta)
			continue
		}
		k := key{delta.User, delta.Instance, start.UnixMilli()}
		i, ok := positions[k]
		if !ok {
			i = len(groups)
			positions[k] = i
			groups = append(groups, group{delta: trafficRollup{User: delta.User, Instance: delta.Instance, Start: start.UnixMilli(), End: end.UnixMilli()}, connections: make(map[util.UUID]struct{})})
		}
		g := &groups[i]
		if delta.RX < 0 || delta.TX < 0 || delta.RX > math.MaxInt64-g.delta.RX || delta.TX > math.MaxInt64-g.delta.TX {
			return errors.New("traffic aggregate counter overflow or negative delta")
		}
		g.delta.RX += delta.RX
		g.delta.TX += delta.TX
		for _, id := range delta.Connections {
			g.connections[id] = struct{}{}
		}
	}
	for _, g := range groups {
		for id := range g.connections {
			g.delta.Connections = append(g.delta.Connections, id)
		}
		sortUUIDs(g.delta.Connections)
		propagated, err := a.addTraffic(ctx, level, g.delta)
		if err != nil {
			return err
		}
		if propagated && level < 2 {
			next = append(next, g.delta)
		}
	}
	if len(next) != 0 {
		return a.addTrafficBatch(ctx, level+1, next, cutoff)
	}
	return nil
}

func (a *trafficAggregation) addTraffic(ctx context.Context, level int, delta trafficRollup) (bool, error) {
	table := trafficTables[level]
	flag := "false"
	if level < 2 {
		flag = "aggregated"
	}
	var raw string
	var propagated bool
	read, err := a.prepare(ctx, "select connections_json,"+flag+" from "+table+" where bucket_start_ms=? and user_id=? and node_instance_id=?")
	if err != nil {
		return false, err
	}
	err = read.QueryRowContext(ctx, a.store.sqlArgs(delta.Start, delta.User, delta.Instance)...).Scan(&raw, &propagated)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return false, err
	}
	connections := delta.Connections
	if err == nil {
		var previous []util.UUID
		if err = json.Unmarshal([]byte(raw), &previous); err != nil {
			return false, err
		}
		connections = mergeConnections(previous, connections)
	}
	encoded, err := json.Marshal(connections)
	if err != nil {
		return false, err
	}
	write, err := a.prepare(ctx, "insert into "+table+`(user_id,node_instance_id,bucket_start_ms,bucket_end_ms,rx_bytes,tx_bytes,connections_json) values(?,?,?,?,?,?,?) on conflict(bucket_start_ms,user_id,node_instance_id) do update set rx_bytes=`+table+`.rx_bytes+excluded.rx_bytes,tx_bytes=`+table+`.tx_bytes+excluded.tx_bytes,connections_json=excluded.connections_json`)
	if err != nil {
		return false, err
	}
	_, err = write.ExecContext(ctx, a.store.sqlArgs(delta.User, delta.Instance, delta.Start, delta.End, delta.RX, delta.TX, string(encoded))...)
	return propagated, err
}

// Callers supply only the selected batch's keys and internal table names.
func (a *trafficAggregation) markAggregated(ctx context.Context, table string, keys []any) error {
	if len(keys) == 0 {
		return nil
	}
	columns, tuple := "node_instance_id,request_id,connection_id", "(?,?,?),"
	if table != "usage_records" {
		// PostgreSQL otherwise resolves an untyped VALUES column to text.
		columns, tuple = "user_id,node_instance_id,bucket_start_ms", "(?,?,cast(? as bigint)),"
	}
	if a.store.dialect == "postgres" {
		if table == "usage_records" {
			tuple = "(cast(? as uuid),cast(? as uuid),cast(? as uuid)),"
		} else {
			tuple = "(cast(? as uuid),cast(? as uuid),cast(? as bigint)),"
		}
	}
	values := strings.TrimSuffix(strings.Repeat(tuple, len(keys)/3), ",")
	_, err := a.tx.ExecContext(ctx, a.store.rebind("update "+table+" set aggregated=true where ("+columns+") in (values "+values+")"), a.store.sqlArgs(keys...)...)
	return err
}

// Each bounded aggregation transaction is independent of retention work.
func (s *SQLStore) AggregateTelemetryBatch(ctx context.Context, at time.Time) (int, error) {
	settings, err := s.GetApplicationSettings()
	if errors.Is(err, storageerrors.ErrNotFound) {
		settings = (model.ApplicationSettings{}).WithTelemetryDefaults()
	} else if err != nil {
		return 0, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	aggregation := trafficAggregation{store: s, tx: tx}
	locked, err := tx.ExecContext(ctx, "update telemetry_settings set id=id where id=1")
	if err != nil {
		return 0, err
	}
	if n, e := locked.RowsAffected(); e != nil || n != 1 {
		return 0, errors.New("telemetry timezone must be initialized before maintenance")
	}
	cutoff := at.Add(-time.Duration(settings.TrafficRetentionDays) * 24 * time.Hour).UnixMilli()
	count := 0
	// Bound raw candidates before the join; otherwise a planner can scan all
	// historical rows per connection before applying the batch limit.
	rows, err := tx.QueryContext(ctx, s.rebind(usageAggregationCandidates), s.sqlArgs(trafficBatchSize)...)
	if err != nil {
		return 0, err
	}
	type rawItem struct {
		request, connection util.UUID
		delta               trafficRollup
	}
	var items []rawItem
	for rows.Next() {
		var v rawItem
		if err = rows.Scan(&v.request, &v.connection, &v.delta.User, &v.delta.Instance, &v.delta.Start, &v.delta.RX, &v.delta.TX); err != nil {
			rows.Close()
			return 0, err
		}
		v.delta.Connections = []util.UUID{v.connection}
		items = append(items, v)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return 0, err
	}
	deltas := make([]trafficRollup, 0, len(items))
	keys := make([]any, 0, len(items)*3)
	for _, v := range items {
		deltas = append(deltas, v.delta)
		keys = append(keys, v.delta.Instance, v.request, v.connection)
	}
	if err = aggregation.addTrafficBatch(ctx, 0, deltas, cutoff); err != nil {
		return 0, err
	}
	if err = aggregation.markAggregated(ctx, "usage_records", keys); err != nil {
		return 0, err
	}
	count += len(items)
	for level, table := range trafficTables[:2] {
		if count >= trafficBatchSize {
			break
		}
		rows, err = tx.QueryContext(ctx, s.rebind("select user_id,node_instance_id,bucket_start_ms,bucket_end_ms,rx_bytes,tx_bytes,connections_json from "+table+" where aggregated=false and bucket_end_ms<=? order by bucket_end_ms limit ?"), s.sqlArgs(at.UnixMilli(), trafficBatchSize-count)...)
		if err != nil {
			return 0, err
		}
		var pending []trafficRollup
		for rows.Next() {
			var v trafficRollup
			var raw string
			if err = rows.Scan(&v.User, &v.Instance, &v.Start, &v.End, &v.RX, &v.TX, &raw); err != nil {
				rows.Close()
				return 0, err
			}
			if err = json.Unmarshal([]byte(raw), &v.Connections); err != nil {
				rows.Close()
				return 0, err
			}
			pending = append(pending, v)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return 0, err
		}
		if err = aggregation.addTrafficBatch(ctx, level+1, pending, cutoff); err != nil {
			return 0, err
		}
		keys = keys[:0]
		for _, v := range pending {
			keys = append(keys, v.User, v.Instance, v.Start)
		}
		if err = aggregation.markAggregated(ctx, table, keys); err != nil {
			return 0, err
		}
		count += len(pending)
	}
	return count, tx.Commit()
}

func (s *SQLStore) CleanupTelemetryBatch(ctx context.Context, at time.Time) (int, error) {
	settings, err := s.GetApplicationSettings()
	if errors.Is(err, storageerrors.ErrNotFound) {
		settings = (model.ApplicationSettings{}).WithTelemetryDefaults()
	} else if err != nil {
		return 0, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	// Coordinate with aggregation in other server processes without sharing
	// a transaction or scheduling cleanup after every aggregation batch.
	if _, err = tx.ExecContext(ctx, "update telemetry_settings set id=id where id=1"); err != nil {
		return 0, err
	}
	cutoff := at.Add(-time.Duration(settings.AvailabilityRetentionDays) * 24 * time.Hour).UnixMilli()
	count := 0
	// Archive exactly the rows removed below, in the same transaction. The
	// deterministic order and telemetry lock keep the two batches identical.
	rawCutoff := at.Add(-time.Duration(settings.TelemetryRetentionDays) * 24 * time.Hour).UnixMilli()
	trafficCutoff := at.Add(-time.Duration(settings.TrafficRetentionDays) * 24 * time.Hour).UnixMilli()
	const archive = `insert into connection_traffic_archive(connection_id,start_ms,rx_bytes,tx_bytes)
 select connection_id,from_ms-from_ms%300000,sum(rx_bytes),sum(tx_bytes)
 from usage_records where (node_instance_id,request_id,connection_id) in (` + usageRetentionCandidates + `) and from_ms>=?
 group by 1,2
 on conflict(connection_id,start_ms) do update set rx_bytes=connection_traffic_archive.rx_bytes+excluded.rx_bytes,tx_bytes=connection_traffic_archive.tx_bytes+excluded.tx_bytes`
	if _, err = tx.ExecContext(ctx, s.rebind(archive), s.sqlArgs(rawCutoff, trafficBatchSize, trafficCutoff)...); err != nil {
		return 0, err
	}
	deletes := []struct {
		q    string
		args []any
	}{
		{`delete from node_online_connections where node_instance_id in (select node_instance_id from node_online_connections group by node_instance_id having max(received_at_ms)<=? limit ?)`, []any{at.Add(-48 * time.Hour).UnixMilli(), trafficBatchSize}},
		{`delete from usage_records where (node_instance_id,request_id,connection_id) in (` + usageRetentionCandidates + `)`, []any{rawCutoff, trafficBatchSize}},
		{`delete from connection_traffic_archive where (connection_id,start_ms) in (select connection_id,start_ms from connection_traffic_archive where start_ms<? order by start_ms limit ?)`, []any{trafficCutoff - 300000, trafficBatchSize}},
		{`delete from node_status_intervals where id in (select id from node_status_intervals where ended_at_ms is not null and ended_at_ms<? limit ?)`, []any{cutoff, trafficBatchSize}},
		{`delete from vpn_state_intervals where (node_instance_id,id) in (select node_instance_id,id from vpn_state_intervals where ended_at_ms<? order by ended_at_ms,node_instance_id,id limit ?)`, []any{cutoff, trafficBatchSize}},
	}
	for _, table := range trafficTables[:2] {
		deletes = append(deletes, struct {
			q    string
			args []any
		}{"delete from " + table + " where (bucket_start_ms,user_id,node_instance_id) in (select bucket_start_ms,user_id,node_instance_id from " + table + " where aggregated=true and bucket_end_ms<=? limit ?)", []any{at.Add(-time.Duration(settings.TrafficRetentionDays) * 24 * time.Hour).UnixMilli(), trafficBatchSize}})
	}
	for _, d := range deletes {
		r, e := tx.ExecContext(ctx, s.rebind(d.q), s.sqlArgs(d.args...)...)
		if e != nil {
			return 0, e
		}
		n, e := r.RowsAffected()
		if e != nil {
			return 0, e
		}
		count += int(n)
	}
	return count, tx.Commit()
}
func (s *SecureStore) AggregateTelemetryBatch(ctx context.Context, at time.Time) (int, error) {
	return s.inner.AggregateTelemetryBatch(ctx, at)
}
func (s *SecureStore) CleanupTelemetryBatch(ctx context.Context, at time.Time) (int, error) {
	return s.inner.CleanupTelemetryBatch(ctx, at)
}
