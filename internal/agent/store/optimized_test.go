package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	commonproto "laz/generated/nodeproto/agentcommon"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	"laz/internal/common/persistence"
	"laz/internal/common/util"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
)

func optimizedStore(t *testing.T, postgres bool) *DB {
	t.Helper()
	if !postgres {
		st, err := Open(filepath.Join(t.TempDir(), "state.db"))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		return st
	}
	dsn := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if dsn == "" {
		t.Skip("set LAZ_TEST_POSTGRES_URL")
	}
	config, err := pgx.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	admin := stdlib.OpenDB(*config)
	schema := fmt.Sprintf("agent_optimized_%d", time.Now().UnixNano())
	if _, err = admin.Exec("create schema " + schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { admin.Exec("drop schema " + schema + " cascade"); admin.Close() })
	config.RuntimeParams["search_path"] = schema
	db := stdlib.OpenDB(*config)
	db.SetMaxOpenConns(1)
	st, err := openSQL(db, persistence.DialectPostgres)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestOptimizedTelemetryStores(t *testing.T) {
	for _, postgres := range []bool{false, true} {
		name := "SQLite"
		if postgres {
			name = "Postgres"
		}
		t.Run(name, func(t *testing.T) {
			for _, test := range []struct {
				name string
				run  func(*testing.T, *DB)
			}{
				{"Batches", testOptimizedBatches},
				{"RepairAndWake", testRepairAndWake},
				{"CacheLifecycle", testCacheLifecycle},
			} {
				t.Run(test.name, func(t *testing.T) { test.run(t, optimizedStore(t, postgres)) })
			}
		})
	}
}

func testOptimizedBatches(t *testing.T, st *DB) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	snapshot := TrafficSnapshot{InvocationID: "11111111111141118111111111111111", CollectedMS: time.Now().UnixMilli()}
	keep := map[util.UUID]AuthUser{}
	var native []string
	for i := 0; i < 1801; i++ {
		id := util.New()
		name := fmt.Sprintf("native-%d", i)
		keep[id] = AuthUser{ConnectionID: id, NativeAuthID: name, NativeMeta: json.RawMessage("{}")}
		native = append(native, name)
		snapshot.Records = append(snapshot.Records, UsageRecord{ConnectionID: id, RXBytes: 10, TXBytes: 20})
	}
	for _, u := range keep {
		if err := st.UpsertAuthUser(ctx, u); err != nil {
			t.Fatal(err)
		}
	}
	found, err := st.GetConnectionIDsByNativeAuthIDs(ctx, append(native, native[0], "missing"))
	if err != nil || len(found) != len(native) {
		t.Fatalf("lookup: %d %v", len(found), err)
	}
	for _, name := range native {
		single, err := st.GetConnectionIDByNativeAuthID(ctx, name)
		if err != nil || single != found[name] {
			t.Fatalf("lookup mismatch: %s %v", name, err)
		}
	}
	if err = st.ObserveTraffic(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	<-st.TelemetryWakeup()
	initial, err := st.ListTelemetryReports(ctx, snapshot.CollectedMS, 100)
	if err != nil || len(initial) != 19 {
		t.Fatalf("reports: %d %v", len(initial), err)
	}
	snapshot.CollectedMS++
	for i := range snapshot.Records {
		snapshot.Records[i].RXBytes += 3
	}
	if err = st.ObserveTraffic(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	<-st.TelemetryWakeup()
	reports, err := st.ListTelemetryReports(ctx, snapshot.CollectedMS, 100)
	if err != nil || len(reports) != 38 {
		t.Fatalf("reports: %d %v", len(reports), err)
	}
	var rx, tx int64
	original := map[util.UUID]string{}
	for _, r := range initial {
		original[r.ID] = string(r.Payload)
	}
	for _, r := range reports {
		if raw, ok := original[r.ID]; ok && raw != string(r.Payload) {
			t.Fatal("immutable report changed")
		}
		var b commonproto.UsageBatch
		if err = proto.Unmarshal(r.Payload, &b); err != nil {
			t.Fatal(err)
		}
		if len(b.Records) > 100 {
			t.Fatal("oversized report")
		}
		for _, r := range b.Records {
			rx += r.RxBytes
			tx += r.TxBytes
		}
	}
	if rx != 1801*13 || tx != 1801*20 {
		t.Fatalf("totals: %d %d", rx, tx)
	}
	for _, r := range snapshot.Records {
		state, err := st.GetConnectionTrafficState(ctx, r.ConnectionID)
		if err != nil || state.ObservedRXBytes != 13 || state.InvocationID != snapshot.InvocationID {
			t.Fatalf("state: %+v %v", state, err)
		}
	}
	// A late backwards baseline rejects an invocation reset after reports have
	// already been inserted, rolling them back without changing any baseline.
	last := snapshot.Records[len(snapshot.Records)-1].ConnectionID
	if _, err = st.exec(ctx, "update connection_traffic_state set observed_ms=? where connection_id=?", snapshot.CollectedMS+10, last); err != nil {
		t.Fatal(err)
	}
	snapshot.InvocationID = "22222222222242228222222222222222"
	snapshot.CollectedMS++
	if err = st.ObserveTraffic(ctx, snapshot); err == nil {
		t.Fatal("accepted backwards reset")
	}
	assertNoTelemetryWake(t, st)
	after, err := st.ListTelemetryReports(ctx, snapshot.CollectedMS, 100)
	if err != nil || len(after) != len(reports) {
		t.Fatalf("rollback reports: %d %v", len(after), err)
	}
	state, err := st.GetConnectionTrafficState(ctx, snapshot.Records[0].ConnectionID)
	if err != nil || state.InvocationID != "11111111111141118111111111111111" {
		t.Fatalf("reset escaped rollback: %+v %v", state, err)
	}
	snapshot.CollectedMS += 20
	if err = st.ObserveTraffic(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	<-st.TelemetryWakeup()
	state, err = st.GetConnectionTrafficState(ctx, last)
	if err != nil || state.InvocationID != snapshot.InvocationID {
		t.Fatalf("reset: %+v %v", state, err)
	}
	if _, err = st.GetConnectionIDsByNativeAuthIDs(ctx, nil); err != nil {
		t.Fatal(err)
	}
}

func assertNoTelemetryWake(t *testing.T, st *DB) {
	t.Helper()
	select {
	case <-st.TelemetryWakeup():
		t.Fatal("unexpected telemetry wake")
	default:
	}
}

func testRepairAndWake(t *testing.T, st *DB) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	next, err := st.NextTelemetryRepair(ctx)
	if err != nil || !next.IsZero() {
		t.Fatalf("empty: %v %v", next, err)
	}
	if st.TelemetryWakeup() != st.TelemetryWakeup() || cap(st.TelemetryWakeup()) != 1 {
		t.Fatal("unstable wake channel")
	}
	now := time.Now().UnixMilli()
	expired := util.New()
	if _, err = st.exec(ctx, "insert into telemetry_reports(id,type,payload,observed_ms) values(?,?,?,?)", expired, "old", []byte{1}, now-TelemetryRetention.Milliseconds()-1000); err != nil {
		t.Fatal(err)
	}
	next, err = st.NextTelemetryRepair(ctx)
	if err != nil || !next.IsZero() {
		t.Fatalf("expired: %v %v", next, err)
	}
	run := util.New()
	if err = st.ObserveRuntime(ctx, run, "active", now); err != nil {
		t.Fatal(err)
	}
	assertNoTelemetryWake(t, st)
	if err = st.ObserveRuntime(ctx, run, "active", now+1000); err != nil {
		t.Fatal(err)
	}
	assertNoTelemetryWake(t, st)
	if err = st.ObserveRuntime(ctx, run, "failed", now+2000); err != nil {
		t.Fatal(err)
	}
	select {
	case <-st.TelemetryWakeup():
	default:
		t.Fatal("missing runtime wake")
	}
	next, err = st.NextTelemetryRepair(ctx)
	if err != nil || next.IsZero() || !next.Equal(time.UnixMilli(0)) {
		t.Fatalf("epoch: %v %v", next, err)
	}
	reports, err := st.ListTelemetryReports(ctx, now+2000, 100)
	if err != nil || len(reports) != 1 {
		t.Fatalf("reports: %d %v", len(reports), err)
	}
	due := now + 60000
	if err = st.DeferTelemetryRepair(ctx, reports[0].ID, due); err != nil {
		t.Fatal(err)
	}
	assertNoTelemetryWake(t, st)
	next, err = st.NextTelemetryRepair(ctx)
	if err != nil || next.UnixMilli() != due {
		t.Fatalf("deferred: %v %v", next, err)
	}
	if err = st.DeleteTelemetryReport(ctx, reports[0].ID); err != nil {
		t.Fatal(err)
	}
	assertNoTelemetryWake(t, st)
	next, err = st.NextTelemetryRepair(ctx)
	if err != nil || !next.IsZero() {
		t.Fatalf("deleted: %v %v", next, err)
	}
	snapshot := TrafficSnapshot{InvocationID: "11111111111141118111111111111111", CollectedMS: now, Records: []UsageRecord{{ConnectionID: util.New()}}}
	if err = st.ObserveTraffic(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	assertNoTelemetryWake(t, st)
	for i := 0; i < 3; i++ {
		snapshot.CollectedMS++
		snapshot.Records[0].RXBytes++
		if err = st.ObserveTraffic(ctx, snapshot); err != nil {
			t.Fatal(err)
		}
	}
	if len(st.TelemetryWakeup()) != 1 {
		t.Fatal("wakes were not coalesced")
	}
	<-st.TelemetryWakeup()
	snapshot.CollectedMS++
	if err = st.ObserveTraffic(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	assertNoTelemetryWake(t, st)
}

func testCacheLifecycle(t *testing.T, st *DB) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := st.SetState(ctx, "key", "value"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	a, err := st.statement(ctx, "select value from sync_state where key = ?")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.statement(ctx, "select value from sync_state where key = ?")
	if err != nil || a != b {
		t.Fatal("statement not reused")
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err = st.GetState(ctx, "key"); !errors.Is(err, sql.ErrConnDone) {
		t.Fatalf("closed: %v", err)
	}
	if err = st.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestTelemetryFailedCommitDoesNotWake(t *testing.T) {
	st := optimizedStore(t, false)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, query := range []string{
		"pragma foreign_keys=on",
		"create table commit_parent(id integer primary key)",
		"create table commit_guard(id integer references commit_parent(id) deferrable initially deferred)",
		"create trigger fail_report_commit after insert on telemetry_reports begin insert into commit_guard values(1); end",
	} {
		if _, err := st.db.ExecContext(ctx, query); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UnixMilli()
	id := util.New()
	for _, invocation := range []string{"11111111111141118111111111111111", "22222222222242228222222222222222"} {
		err := st.ObserveTraffic(ctx, TrafficSnapshot{InvocationID: invocation, CollectedMS: now, Records: []UsageRecord{{ConnectionID: id, RXBytes: 10}}})
		if err == nil || !strings.Contains(err.Error(), "FOREIGN KEY") {
			t.Fatalf("expected deferred commit failure: %v", err)
		}
		assertNoTelemetryWake(t, st)
		state, err := st.GetConnectionTrafficState(ctx, id)
		if err != nil || state.ObservedMS != 0 {
			t.Fatalf("failed commit baseline: %+v %v", state, err)
		}
	}
	run := util.New()
	if err := st.ObserveRuntime(ctx, run, "active", now); err != nil {
		t.Fatal(err)
	}
	if err := st.ObserveRuntime(ctx, run, "failed", now+1000); err == nil {
		t.Fatal("runtime commit succeeded")
	}
	assertNoTelemetryWake(t, st)
	reports, err := st.ListTelemetryReports(ctx, now+1000, 100)
	if err != nil || len(reports) != 0 {
		t.Fatalf("failed commit reports: %d %v", len(reports), err)
	}
}
