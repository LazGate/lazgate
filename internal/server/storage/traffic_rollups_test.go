package store

import (
	"context"
	"fmt"
	"laz/internal/server/common/calendar"
	"math"
	"strings"
	"sync"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func drainTraffic(t *testing.T, s *SQLStore, at time.Time) {
	t.Helper()
	for i := 0; i < 30; i++ {
		n, err := s.AggregateTelemetryBatch(context.Background(), at)
		if err != nil {
			t.Fatal(err)
		}
		cleaned, err := s.CleanupTelemetryBatch(context.Background(), at)
		if err != nil {
			t.Fatal(err)
		}
		n += cleaned
		if n == 0 {
			return
		}
	}
	t.Fatal("maintenance did not converge")
}
func TestTrafficRollups(t *testing.T) { testTrafficRollups(t, openTargetSQLite(t)) }

func TestGroupedTrafficBatch(t *testing.T) { testGroupedTrafficBatch(t, openTargetSQLite(t)) }

func TestAggregationBatchMarkUsesKeys(t *testing.T) {
	s := openTargetSQLite(t)
	for _, table := range append([]string{"usage_records"}, trafficTables[:2]...) {
		columns, tuple := "node_instance_id,request_id,connection_id", "('n','r','c')"
		if table != "usage_records" {
			columns, tuple = "user_id,node_instance_id,bucket_start_ms", "('u','n',cast(1 as bigint))"
		}
		rows, err := s.db.Query("explain query plan update " + table + " set aggregated=true where (" + columns + ") in (values " + tuple + "," + tuple + ")")
		if err != nil {
			t.Fatal(err)
		}
		var plan string
		for rows.Next() {
			var id, parent, unused int
			var detail string
			if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
				rows.Close()
				t.Fatal(err)
			}
			plan += detail + "\n"
		}
		if err = rows.Err(); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		rows.Close()
		if !strings.Contains(plan, "SEARCH "+table+" USING") || !strings.Contains(plan, "sqlite_autoindex_"+table) || strings.Contains(plan, "SCAN "+table) {
			t.Fatalf("batch update does not use keys: %s", plan)
		}
	}
}

func testGroupedTrafficBatch(t *testing.T, s *SQLStore) {
	t.Helper()
	if err := s.InitializeTelemetry(""); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 10, 12, 0, 0, 0, s.trafficLocation())
	u := mustCreateUser(t, s, "grouped-traffic")
	n := mustCreateNode(t, s, model.NodeTypeNativeHy2, "grouped-traffic")
	instance, err := s.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.62"})
	if err != nil {
		t.Fatal(err)
	}
	var ids []util.UUID
	for _, name := range []string{"one", "two"} {
		b, err := s.CreateConnectionBundle(testHysteriaBundle(u.ID, n.ID, name))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, b.Connection.ID)
	}
	tx, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	insert, err := tx.Prepare(s.rebind(`insert into usage_records(request_id,connection_id,node_instance_id,from_ms,to_ms,received_at_ms,rx_bytes,tx_bytes) values(?,?,?,?,?,?,2,1)`))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 501; i++ {
		from := at.Add(-time.Duration(1+i%2) * time.Hour).UnixMilli()
		if _, err = insert.Exec(s.sqlArgs(testUUID(fmt.Sprintf("grouped-%04d", i)), ids[i%2], instance.ID, from, from+1, at.UnixMilli()+int64(i))...); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	badStart, badEnd := calendar.CalendarBucket(at.Add(-2*time.Hour), "hour", s.trafficLocation())
	if _, err = s.exec(`insert into traffic_hourly(user_id,node_instance_id,bucket_start_ms,bucket_end_ms,rx_bytes,tx_bytes,connections_json) values(?,?,?,?,0,0,'{')`, u.ID, instance.ID, badStart.UnixMilli(), badEnd.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AggregateTelemetryBatch(context.Background(), at); err == nil {
		t.Fatal("corrupt second group must roll back the first group")
	}
	var unchanged int
	if err = s.queryRow(`select count(*) from usage_records where node_instance_id=? and aggregated=false`, instance.ID).Scan(&unchanged); err != nil || unchanged != 501 {
		t.Fatal("failed batch marked source rows", unchanged, err)
	}
	if err = s.queryRow(`select count(*) from traffic_hourly where node_instance_id=?`, instance.ID).Scan(&unchanged); err != nil || unchanged != 1 {
		t.Fatal("first group survived rollback", unchanged, err)
	}
	if _, err = s.exec(`update traffic_hourly set connections_json='[]' where node_instance_id=?`, instance.ID); err != nil {
		t.Fatal(err)
	}
	if count, err := s.AggregateTelemetryBatch(context.Background(), at); err != nil || count != 500 {
		t.Fatal(count, err)
	}
	var pending int
	if err = s.queryRow(`select count(*) from usage_records where node_instance_id=? and aggregated=false`, instance.ID).Scan(&pending); err != nil || pending != 1 {
		t.Fatal(pending, err)
	}
	var flag bool
	if err = s.queryRow(`select aggregated from usage_records where node_instance_id=? and request_id=?`, instance.ID, testUUID("grouped-0500")).Scan(&flag); err != nil || flag {
		t.Fatal("unselected row was marked", flag, err)
	}
	var sum int64
	if err = s.queryRow(`select sum(tx_bytes) from traffic_hourly where node_instance_id=?`, instance.ID).Scan(&sum); err != nil || sum != 500 {
		t.Fatal(sum, err)
	}
	settledAt := at.AddDate(0, 0, 1)
	drainTraffic(t, s, settledAt)
	check := func(want int64) {
		t.Helper()
		for level := 0; level < 3; level++ {
			from, to := calendar.CalendarBucket(at, "month", s.trafficLocation())
			rows, err := s.readTraffic(from.UnixMilli(), to.UnixMilli(), level, u.ID, instance.ID)
			if err != nil {
				t.Fatal(err)
			}
			var rx, tx int64
			all := map[util.UUID]bool{}
			for _, r := range rows {
				rx += r.RX
				tx += r.TX
				for _, id := range r.Connections {
					all[id] = true
				}
			}
			if tx != want || rx != want*2 || len(all) != 2 {
				t.Fatalf("level=%d rx=%d tx=%d connections=%v", level, rx, tx, all)
			}
		}
	}
	check(501)
	// Both old hours have propagated through the same day into the month.
	// Late deltas must reach every level without resending previous totals.
	for i, id := range ids {
		from := at.Add(-time.Duration(i+1) * time.Hour).UnixMilli()
		if _, _, err = s.ApplyUsageRecords(testUUID(fmt.Sprintf("grouped-late-%d", i)), instance.ID, []model.UsageRecord{{ConnectionID: id, FromMS: from, ToMS: from + 1, RXBytes: 2, TXBytes: 1}}); err != nil {
			t.Fatal(err)
		}
	}
	drainTraffic(t, s, settledAt)
	check(503)
	tx, err = s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	a := trafficAggregation{store: s, tx: tx}
	deltas := []trafficRollup{{User: u.ID, Instance: instance.ID, Start: at.UnixMilli(), TX: math.MaxInt64}, {User: u.ID, Instance: instance.ID, Start: at.UnixMilli(), TX: 1}}
	if err = a.addTrafficBatch(context.Background(), 0, deltas, 0); err == nil {
		t.Fatal("group counter overflow was accepted")
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
}

func TestAggregationStatementLifetime(t *testing.T) {
	testAggregationStatementLifetime(t, openTargetSQLite(t))
}

func testAggregationStatementLifetime(t *testing.T, s *SQLStore) {
	t.Helper()
	ctx := context.Background()
	for _, commit := range []bool{true, false} {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		a := trafficAggregation{store: s, tx: tx}
		first, err := a.prepare(ctx, "select cast(? as bigint)")
		if err != nil {
			t.Fatal(err)
		}
		for _, value := range []int64{42, 7} {
			stmt, err := a.prepare(ctx, "select cast(? as bigint)")
			if err != nil || stmt != first || len(a.statements) != 1 {
				t.Fatalf("statement was not reused: %v", err)
			}
			var got int64
			if err = stmt.QueryRowContext(ctx, value).Scan(&got); err != nil || got != value {
				t.Fatalf("bindings leaked: got=%d want=%d err=%v", got, value, err)
			}
		}
		if commit {
			err = tx.Commit()
		} else {
			err = tx.Rollback()
		}
		if err != nil {
			t.Fatal(err)
		}
		var got int64
		if err = first.QueryRowContext(ctx, 1).Scan(&got); err == nil {
			t.Fatal("prepared statement survived its transaction")
		}
	}
}

func testTrafficRollups(t *testing.T, s *SQLStore) {
	if err := s.InitializeTelemetry("Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	if err := s.InitializeTelemetry("UTC"); err == nil {
		t.Fatal("timezone changed")
	}
	loc, _ := time.LoadLocation("Europe/Berlin")
	at := time.Date(2026, 1, 10, 10, 30, 0, 0, loc)
	user := mustCreateUser(t, s, "rollup-user")
	node := mustCreateNode(t, s, model.NodeTypeNativeHy2, "rollup-node")
	instance, err := s.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.50"})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := s.CreateConnectionBundle(testHysteriaBundle(user.ID, node.ID, "Phone"))
	if err != nil {
		t.Fatal(err)
	}
	add := func(id string, bytes int64) {
		t.Helper()
		_, _, e := s.ApplyUsageRecords(testUUID("rollup-"+id), instance.ID, []model.UsageRecord{{ConnectionID: bundle.Connection.ID, FromMS: at.Add(-15 * time.Minute).UnixMilli(), ToMS: at.UnixMilli(), TXBytes: bytes, RXBytes: bytes * 2}})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.exec("update usage_records set received_at_ms=? where request_id=?", at.UnixMilli(), testUUID("rollup-"+id)); e != nil {
			t.Fatal(e)
		}
	}
	check := func(level int, want int64) {
		t.Helper()
		rows, e := s.readTraffic(time.Date(2026, 1, 1, 0, 0, 0, 0, loc).UnixMilli(), time.Date(2026, 2, 1, 0, 0, 0, 0, loc).UnixMilli(), level, user.ID, instance.ID)
		if e != nil {
			t.Fatal(e)
		}
		var sum int64
		for _, r := range rows {
			sum += r.TX
			if len(r.Connections) != 1 || r.Connections[0] != bundle.Connection.ID {
				t.Fatal(r)
			}
		}
		if sum != want {
			t.Fatalf("level %d total=%d want=%d rows=%+v", level, sum, want, rows)
		}
	}
	add("first", 10)
	for level := 0; level < 3; level++ {
		check(level, 10)
	}
	for _, moment := range []time.Time{at, at.Add(2 * time.Hour), at.AddDate(0, 0, 1)} {
		drainTraffic(t, s, moment)
		for level := 0; level < 3; level++ {
			check(level, 10)
		}
	}
	add("late", 3)
	for level := 0; level < 3; level++ {
		check(level, 13)
	}
	drainTraffic(t, s, at.AddDate(0, 0, 1))
	for level := 0; level < 3; level++ {
		check(level, 13)
	}
	add("late", 3)
	drainTraffic(t, s, at.AddDate(0, 0, 1))
	check(2, 13)
	later := at.AddDate(0, 2, 0)
	drainTraffic(t, s, later)
	for _, table := range []string{"traffic_hourly", "traffic_daily"} {
		var n int
		if e := s.queryRow("select count(*) from "+table+" where user_id=?", user.ID).Scan(&n); e != nil || n != 0 {
			t.Fatal(table, n, e)
		}
	}
	check(2, 13)
	// A very late record must go straight to the surviving monthly aggregate.
	add("very-late", 7)
	if _, err = s.exec("update usage_records set received_at_ms=? where request_id=?", later.UnixMilli(), testUUID("rollup-very-late")); err != nil {
		t.Fatal(err)
	}
	check(2, 20)
	drainTraffic(t, s, later)
	check(2, 20)
	var recent int
	if err = s.queryRow("select count(*) from usage_records where request_id=?", testUUID("rollup-very-late")).Scan(&recent); err != nil || recent != 1 {
		t.Fatal("late receipt deleted by collection time", recent, err)
	}
	var total int64
	if e := s.queryRow("select tx_bytes from connection_usage_totals where connection_id=?", bundle.Connection.ID).Scan(&total); e != nil || total != 20 {
		t.Fatal(total, e)
	}
	for _, table := range []string{"traffic_hourly", "traffic_daily"} {
		var n int
		s.queryRow("select count(*) from "+table+" where user_id=?", user.ID).Scan(&n)
		if n != 0 {
			t.Fatal("deleted level recreated", table)
		}
	}
}

func TestRollupConcurrencyAndRollback(t *testing.T) {
	testRollupConcurrencyAndRollback(t, openTargetSQLite(t))
}
func testRollupConcurrencyAndRollback(t *testing.T, s *SQLStore) {
	if err := s.InitializeTelemetry(""); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	u := mustCreateUser(t, s, "rollup-concurrent")
	n := mustCreateNode(t, s, model.NodeTypeNativeHy2, "rollup-concurrent")
	instance, err := s.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.61"})
	if err != nil {
		t.Fatal(err)
	}
	start, end := calendar.CalendarBucket(at, "hour", s.trafficLocation())
	for _, name := range []string{"one", "two"} {
		b, e := s.CreateConnectionBundle(testHysteriaBundle(u.ID, n.ID, name))
		if e != nil {
			t.Fatal(e)
		}
		if _, _, e = s.ApplyUsageRecords(testUUID("concurrent-"+name), instance.ID, []model.UsageRecord{{ConnectionID: b.Connection.ID, FromMS: at.UnixMilli(), ToMS: at.UnixMilli() + 1, TXBytes: 10}}); e != nil {
			t.Fatal(e)
		}
	}
	if _, err = s.exec(`insert into traffic_hourly(user_id,node_instance_id,bucket_start_ms,bucket_end_ms,rx_bytes,tx_bytes,connections_json) values(?,?,?,?,0,0,'{')`, u.ID, instance.ID, start.UnixMilli(), end.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.AggregateTelemetryBatch(context.Background(), at); err == nil {
		t.Fatal("corruption must roll back")
	}
	var pending int
	if err = s.queryRow("select count(*) from usage_records where request_id in (?,?) and aggregated=false", testUUID("concurrent-one"), testUUID("concurrent-two")).Scan(&pending); err != nil || pending != 2 {
		t.Fatal(pending, err)
	}
	if _, err = s.exec("update traffic_hourly set connections_json='[]' where user_id=?", u.ID); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := s.AggregateTelemetryBatch(context.Background(), at)
			if e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	rows, err := s.readTraffic(start.UnixMilli(), end.UnixMilli(), 0, u.ID, instance.ID)
	if err != nil || len(rows) != 1 || rows[0].TX != 20 || len(rows[0].Connections) != 2 {
		t.Fatalf("double accounting or lost connections: %+v %v", rows, err)
	}
}

func TestStatusRetentionKeepsOpenAndCrossingIntervals(t *testing.T) {
	s := openTargetSQLite(t)
	if err := s.InitializeTelemetry("UTC"); err != nil {
		t.Fatal(err)
	}
	n := mustCreateNode(t, s, model.NodeTypeNativeHy2, "retention-node")
	instance, err := s.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.62"})
	if err != nil {
		t.Fatal(err)
	}
	agent, err := s.CreateAgentInstallation(model.AgentInstallation{NodeInstanceID: instance.ID, AgentType: "hysteria2", CertificateFingerprintSHA256: testHash("retention-fingerprint")})
	if err != nil {
		t.Fatal(err)
	}
	policy := (model.ApplicationSettings{Name: "retention"}).WithTelemetryDefaults()
	policy.AvailabilityRetentionDays = 4
	if err = s.SaveApplicationSettings(policy); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	cutoff := at.Add(-4 * 24 * time.Hour).UnixMilli()
	for id, finish := range map[string]any{"old": cutoff - 1, "boundary": cutoff, "crossing": cutoff + 1, "open": nil} {
		if _, err = s.exec(`insert into node_status_intervals(id,agent_installation_id,node_instance_id,status,started_at_ms,ended_at_ms) values(?,?,?,'offline',?,?)`, testUUID(id), agent.ID, instance.ID, cutoff-86400000, finish); err != nil {
			t.Fatal(err)
		}
	}
	drainTraffic(t, s, at)
	var count int
	if err = s.queryRow("select count(*) from node_status_intervals").Scan(&count); err != nil || count != 3 {
		t.Fatal(count, err)
	}
	var earliest int64
	if err = s.queryRow("select min(started_at_ms) from node_status_intervals").Scan(&earliest); err != nil || earliest != cutoff-86400000 {
		t.Fatal("start was truncated", earliest, err)
	}
}
