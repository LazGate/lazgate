package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"laz/internal/common/util"
)

func TestNextTelemetryRepairSkipsExpiredInDueOrder(t *testing.T) {
	st := optimizedStore(t, false)
	ctx := context.Background()
	now := time.Now()
	expired := now.Add(-st.TelemetryRetention() - time.Hour).UnixMilli()
	early, late := util.New(), util.New()
	for _, row := range []struct {
		id            util.UUID
		observed, due int64
	}{
		{util.New(), expired, 0},
		{late, now.UnixMilli(), now.Add(time.Hour).UnixMilli()},
		{early, now.UnixMilli(), 0},
	} {
		if _, err := st.exec(ctx, "insert into telemetry_reports(id,type,payload,observed_ms,repair_at_ms) values(?,?,?,?,?)", row.id, "traffic_batch", []byte{1}, row.observed, row.due); err != nil {
			t.Fatal(err)
		}
	}
	assertNext := func(want time.Time) {
		t.Helper()
		got, err := st.NextTelemetryRepair(ctx)
		if err != nil || !got.Equal(want) {
			t.Fatalf("next = %v, %v; want %v", got, err, want)
		}
	}
	assertNext(time.UnixMilli(0))
	if err := st.DeleteTelemetryReport(ctx, early); err != nil {
		t.Fatal(err)
	}
	assertNext(time.UnixMilli(now.Add(time.Hour).UnixMilli()))
	if err := st.DeleteTelemetryReport(ctx, late); err != nil {
		t.Fatal(err)
	}
	assertNext(time.Time{})
	if err := st.CleanupTelemetry(ctx, now.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	assertNext(time.Time{})
}

func TestNextTelemetryRepairUsesDueIndexWithoutSort(t *testing.T) {
	st := optimizedStore(t, false)
	rows, err := st.query(context.Background(), "explain query plan "+st.nextTelemetryRepairSQL(), time.Now().Add(-st.TelemetryRetention()).UnixMilli())
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	usesIndex := false
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		usesIndex = usesIndex || strings.Contains(detail, "telemetry_reports_repair")
		if strings.Contains(detail, "TEMP B-TREE") || strings.Contains(detail, "telemetry_reports_expiry") {
			t.Fatalf("unbounded repair plan: %s", detail)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !usesIndex {
		t.Fatal("repair index not used")
	}
}
