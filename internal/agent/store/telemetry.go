package store

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/hex"
	"errors"
	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/persistence"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
	"time"

	"google.golang.org/protobuf/proto"
)

const TelemetryRetention = 14 * 24 * time.Hour
const RuntimeSegment = time.Minute

type TelemetryReport struct {
	ID         util.UUID
	Type       string
	Payload    []byte
	ObservedMS int64
}

const insertReportSQL = `insert into telemetry_reports(id,type,payload,observed_ms) values(?,?,?,?)`

func (s *DB) insertReport(ctx context.Context, stmt *sql.Stmt, typ string, at int64, value proto.Message) error {
	raw, err := proto.Marshal(value)
	if err != nil {
		return err
	}
	_, err = stmt.ExecContext(ctx, s.sqlArgs(util.New(), typ, raw, at)...)
	return err
}

// Baselines and immutable reports always commit together, before touching outbox.
func (s *DB) ObserveTraffic(ctx context.Context, snapshot TrafficSnapshot) error {
	invocation, invocationErr := hex.DecodeString(snapshot.InvocationID)
	if invocationErr != nil || len(invocation) != 16 || bytes.Equal(invocation, make([]byte, 16)) || snapshot.CollectedMS <= 0 {
		return errors.New("traffic observation requires invocation and time")
	}
	snapshot.InvocationID = hex.EncodeToString(invocation)
	seen := map[util.UUID]bool{}
	for _, r := range snapshot.Records {
		if r.ConnectionID.IsZero() || r.RXBytes < 0 || r.TXBytes < 0 || seen[r.ConnectionID] {
			return errors.New("invalid traffic observation")
		}
		seen[r.ConnectionID] = true
	}
	reads, writes := baselineQueries(snapshot, util.UUID(invocation))
	queries := []string{insertReportSQL}
	for _, q := range reads {
		queries = append(queries, q.query)
	}
	for _, q := range writes {
		queries = append(queries, q.query)
	}
	statements, err := s.prepareAll(ctx, queries...)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	report := tx.StmtContext(ctx, statements[insertReportSQL])
	previous, err := s.readBaselines(ctx, tx, statements, reads)
	if err != nil {
		return err
	}
	inserted := false
	batches := map[int64]*commonproto.UsageBatch{}
	for _, r := range snapshot.Records {
		prev := previous[r.ConnectionID]
		if prev.ObservedMS > snapshot.CollectedMS {
			return errors.New("traffic observation moved backwards")
		}
		from := prev.ObservedMS
		if from == 0 {
			from = snapshot.CollectedMS
		}
		delta := r
		if prev.InvocationID == snapshot.InvocationID {
			delta.RXBytes = cumulativeDelta(r.RXBytes, prev.ObservedRXBytes)
			delta.TXBytes = cumulativeDelta(r.TXBytes, prev.ObservedTXBytes)
		}
		if delta.RXBytes > 0 || delta.TXBytes > 0 {
			b := batches[from]
			if b == nil {
				b = &commonproto.UsageBatch{FromMs: from, ToMs: snapshot.CollectedMS}
				batches[from] = b
			}
			b.Records = append(b.Records, &commonproto.UsageRecord{ConnectionId: protocol.ToProtoUUID(delta.ConnectionID), RxBytes: delta.RXBytes, TxBytes: delta.TXBytes})
			if len(b.Records) == 100 {
				if err = s.insertReport(ctx, report, "traffic_batch", snapshot.CollectedMS, b); err != nil {
					return err
				}
				delete(batches, from)
				inserted = true
			}
		}
	}
	for _, q := range writes {
		if _, err = tx.StmtContext(ctx, statements[q.query]).ExecContext(ctx, s.sqlArgs(q.args...)...); err != nil {
			return err
		}
	}
	for _, b := range batches {
		if err = s.insertReport(ctx, report, "traffic_batch", snapshot.CollectedMS, b); err != nil {
			return err
		}
		inserted = true
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if inserted {
		s.signalTelemetry()
	}
	return nil
}

func cumulativeDelta(current, previous int64) int64 {
	if current < previous {
		return current
	}
	return current - previous
}

func (s *DB) GetConnectionTrafficState(ctx context.Context, id util.UUID) (ConnectionTrafficState, error) {
	v := ConnectionTrafficState{ConnectionID: id}
	var invocation util.UUID
	err := s.queryRow(ctx, `select observed_rx_bytes,observed_tx_bytes,observed_ms,invocation_id from connection_traffic_state where connection_id=?`, id).Scan(&v.ObservedRXBytes, &v.ObservedTXBytes, &v.ObservedMS, strictUUID{&invocation})
	if err == nil {
		v.InvocationID = hex.EncodeToString(invocation[:])
	}
	if errors.Is(err, sql.ErrNoRows) {
		err = nil
	}
	return v, err
}

// A new agent run never fills an unobserved gap with the previous VPN status.
func (s *DB) ObserveRuntime(ctx context.Context, run util.UUID, status string, at int64) error {
	return s.ObserveRuntimeInterval(ctx, run, status, at, s.runtimeFreshness()/3)
}

// Record the interval actually used by the running timer, including a failed
// settings command whose durable snapshot has not yet been fully applied.
func (s *DB) ObserveRuntimeInterval(ctx context.Context, run util.UUID, status string, at int64, interval time.Duration) error {
	const read = `select run_id,status,started_ms,observed_ms,heartbeat_interval_seconds from vpn_observation where id=1`
	const write = `insert into vpn_observation(id,run_id,status,started_ms,observed_ms,heartbeat_interval_seconds) values(1,?,?,?,?,?) on conflict(id) do update set run_id=excluded.run_id,status=excluded.status,started_ms=excluded.started_ms,observed_ms=excluded.observed_ms,heartbeat_interval_seconds=excluded.heartbeat_interval_seconds`
	statements, err := s.prepareAll(ctx, insertReportSQL, read, write)
	if err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	report := tx.StmtContext(ctx, statements[insertReportSQL])
	inserted := false
	var oldRun util.UUID
	var oldStatus string
	var start, last int64
	var previousInterval int64
	err = tx.StmtContext(ctx, statements[read]).QueryRowContext(ctx).Scan(strictUUID{&oldRun}, &oldStatus, &start, &last, &previousInterval)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if last > at {
		return errors.New("runtime observation moved backwards")
	}
	if oldRun != run || oldStatus != status || at-start >= RuntimeSegment.Milliseconds() {
		end := at
		if oldRun != run || at-last > previousInterval*3*1000 {
			end = last
		}
		if start > 0 && end > start {
			if err = s.insertReport(ctx, report, "vpn_state", end, &commonproto.VPNState{FromMs: start, ToMs: end, Status: oldStatus}); err != nil {
				return err
			}
			inserted = true
			if last > 0 && end == last && at > last {
				if err = s.insertReport(ctx, report, "vpn_state", at, &commonproto.VPNState{FromMs: last, ToMs: at, Status: "unknown"}); err != nil {
					return err
				}
			}
		}
		start = at
	}
	_, err = tx.StmtContext(ctx, statements[write]).ExecContext(ctx, s.sqlArgs(run, status, start, at, int64(interval/time.Second))...)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	if inserted {
		s.signalTelemetry()
	}
	return nil
}

func (s *DB) ListTelemetryReports(ctx context.Context, at int64, limit int) ([]TelemetryReport, error) {
	rows, err := s.query(ctx, `select id,type,payload,observed_ms from telemetry_reports where repair_at_ms<=? and observed_ms>? order by repair_at_ms,id limit ?`, at, at-s.TelemetryRetention().Milliseconds(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []TelemetryReport
	for rows.Next() {
		var r TelemetryReport
		if err = rows.Scan(strictUUID{&r.ID}, &r.Type, &r.Payload, &r.ObservedMS); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}
func (s *DB) DeferTelemetryRepair(ctx context.Context, id util.UUID, at int64) error {
	_, err := s.exec(ctx, `update telemetry_reports set repair_at_ms=? where id=?`, at, id)
	return err
}
func (s *DB) DeleteTelemetryReport(ctx context.Context, id util.UUID) error {
	_, err := s.exec(ctx, `delete from telemetry_reports where id=?`, id)
	return err
}
func (s *DB) CleanupTelemetry(ctx context.Context, at int64) error {
	_, err := s.exec(ctx, `delete from telemetry_reports where id in (select id from telemetry_reports where observed_ms<=? order by observed_ms limit 1000)`, at-s.TelemetryRetention().Milliseconds())
	return err
}

// NextTelemetryRepair walks the repair index, ignoring expired reports.
// Unix epoch is a valid due time and must not become Go's zero time.
func (s *DB) NextTelemetryRepair(ctx context.Context) (time.Time, error) {
	var at int64
	err := s.queryRow(ctx, s.nextTelemetryRepairSQL(),
		time.Now().Add(-s.TelemetryRetention()).UnixMilli()).Scan(&at)
	if errors.Is(err, sql.ErrNoRows) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	return time.UnixMilli(at), nil
}

func (s *DB) nextTelemetryRepairSQL() string {
	from := "telemetry_reports"
	if s.dialect == persistence.DialectSQLite {
		// An expiry-index scan followed by sorting reads the entire live backlog
		// on every delivery wakeup. Walk due times and stop at the first live row.
		from += " indexed by telemetry_reports_repair"
	}
	return "select repair_at_ms from " + from + " where observed_ms>? order by repair_at_ms,id limit 1"
}

func (s *DB) TelemetryWakeup() <-chan struct{} {
	s.telemetryWakeOnce.Do(func() { s.telemetryWake = make(chan struct{}, 1) })
	return s.telemetryWake
}

func (s *DB) signalTelemetry() {
	s.TelemetryWakeup()
	select {
	case s.telemetryWake <- struct{}{}:
	default:
	}
}
