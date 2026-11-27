package main

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"laz/internal/agent/store"
	"laz/internal/common/util"
)

func TestOfflineSeedAndRetentionGuard(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "state.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	db, err := offlineSQL(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	connections := make([]connection, 150)
	for i := range connections {
		connections[i].ID = util.New()
	}
	end := time.Now().Add(-14 * 24 * time.Hour).Truncate(time.Second)
	if err := seedOffline(ctx, st, connections, 4, end); err != nil {
		t.Fatal(err)
	}
	counts, err := offlineCounts(ctx, db, "select type,count(*) from telemetry_reports group by type")
	if err != nil {
		t.Fatal(err)
	}
	if counts["traffic_batch"] != 8 || counts["vpn_state"] != 2 {
		t.Fatalf("counts: %v", counts)
	}
	for _, c := range connections {
		v, err := st.GetConnectionTrafficState(ctx, c.ID)
		if err != nil {
			t.Fatal(err)
		}
		if v.ObservedRXBytes != 4*65536 || v.ObservedTXBytes != 4*1048576 || v.ObservedMS != end.UnixMilli() {
			t.Fatalf("baseline: %+v", v)
		}
	}
	var before, after string
	if err := db.QueryRow("select group_concat(hex(payload),'|') from (select payload from telemetry_reports order by id)").Scan(&before); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec("update telemetry_reports set observed_ms=?", time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow("select group_concat(hex(payload),'|') from (select payload from telemetry_reports order by id)").Scan(&after); err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Fatal("retention guard changed payloads")
	}
	wrapped := &offlineStore{st}
	if err := wrapped.ObserveRuntime(ctx, util.New(), "", time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if err := wrapped.ObserveRuntimeInterval(ctx, util.New(), "", time.Now().Add(time.Duration(i)*time.Minute).UnixMilli(), 20*time.Second); err != nil {
			t.Fatal(err)
		}
	}
	if err := wrapped.ObserveTraffic(ctx, store.TrafficSnapshot{}); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRow("select count(*) from telemetry_reports").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 10 {
		t.Fatalf("drain observations changed source: %d", n)
	}
	if _, ok := any(wrapped).(interface{ TelemetryWakeup() <-chan struct{} }); !ok {
		t.Fatal("lost wakeup interface")
	}
	if _, ok := any(wrapped).(interface {
		NextTelemetryRepair(context.Context) (time.Time, error)
	}); !ok {
		t.Fatal("lost schedule interface")
	}
	if _, ok := any(wrapped).(interface {
		DeleteTelemetryReports(context.Context, []util.UUID) error
	}); !ok {
		t.Fatal("lost batch interface")
	}
}
