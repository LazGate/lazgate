package store

import (
	"context"
	"fmt"
	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/util"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
)

func TestIntervalTrafficRestartsAndAtomicity(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "agent.db")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Hour).UnixMilli()
	for i, v := range []struct {
		id     string
		rx, tx int64
	}{
		{"11111111111141118111111111111111", 100, 50}, {"11111111111141118111111111111111", 110, 60}, {"11111111111141118111111111111111", 5, 70}, {"11111111111141118111111111111111", 8, 72}, {"22222222222242228222222222222222", 200, 100}, {"22222222222242228222222222222222", 205, 102},
	} {
		if err = st.ObserveTraffic(ctx, TrafficSnapshot{InvocationID: v.id, CollectedMS: at + int64(i)*30000, Records: []UsageRecord{{ConnectionID: util.MustParse("63000000-0000-0000-0000-000000000000"), RXBytes: v.rx, TXBytes: v.tx}}}); err != nil {
			t.Fatal(err)
		}
	}
	st.Close()
	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err = st.ObserveTraffic(ctx, TrafficSnapshot{InvocationID: "22222222222242228222222222222222", CollectedMS: at + 180000, Records: []UsageRecord{{ConnectionID: util.MustParse("63000000-0000-0000-0000-000000000000"), RXBytes: 205, TXBytes: 102}}}); err != nil {
		t.Fatal(err)
	}
	reports, err := st.ListTelemetryReports(ctx, time.Now().UnixMilli(), 100)
	if err != nil {
		t.Fatal(err)
	}
	var rx, tx int64
	for _, r := range reports {
		var b commonproto.UsageBatch
		if err = proto.Unmarshal(r.Payload, &b); err != nil {
			t.Fatal(err)
		}
		rx += b.Records[0].RxBytes
		tx += b.Records[0].TxBytes
	}
	if rx != 323 || tx != 174 || len(reports) != 6 {
		t.Fatalf("rx=%d tx=%d reports=%d", rx, tx, len(reports))
	}
	before, _ := st.GetConnectionTrafficState(ctx, util.MustParse("63000000-0000-0000-0000-000000000000"))
	err = st.ObserveTraffic(ctx, TrafficSnapshot{InvocationID: "22222222222242228222222222222222", CollectedMS: at + 210000, Records: []UsageRecord{{ConnectionID: util.MustParse("63000000-0000-0000-0000-000000000000"), RXBytes: 999}, {ConnectionID: util.MustParse("62616400-0000-0000-0000-000000000000"), RXBytes: -1}}})
	if err == nil {
		t.Fatal("accepted invalid snapshot")
	}
	after, _ := st.GetConnectionTrafficState(ctx, util.MustParse("63000000-0000-0000-0000-000000000000"))
	if before != after {
		t.Fatal("baseline escaped rolled back transaction")
	}
	reports2, _ := st.ListTelemetryReports(ctx, time.Now().UnixMilli(), 100)
	if len(reports2) != len(reports) {
		t.Fatal("report escaped transaction")
	}
}
func TestReportsBoundedAndExpiryKeepsBaseline(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	at := time.Now().Add(-15 * 24 * time.Hour).UnixMilli()
	snapshot := TrafficSnapshot{InvocationID: "11111111111141118111111111111111", CollectedMS: at}
	for i := 0; i < 201; i++ {
		snapshot.Records = append(snapshot.Records, UsageRecord{ConnectionID: util.MustParse(fmt.Sprintf("00000000-0000-4000-8000-%012x", i+1)), RXBytes: 1})
	}
	if err = st.ObserveTraffic(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	reports, err := st.ListTelemetryReports(ctx, at, 2)
	if err != nil || len(reports) != 2 {
		t.Fatalf("%v %v", reports, err)
	}
	for _, r := range reports {
		if err = st.DeferTelemetryRepair(ctx, r.ID, at+60000); err != nil {
			t.Fatal(err)
		}
	}
	reports, _ = st.ListTelemetryReports(ctx, at, 2)
	if len(reports) != 1 {
		t.Fatal("repair rescanned deferred reports")
	}
	if err = st.CleanupTelemetry(ctx, time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	var count int
	st.db.QueryRow("select count(*) from telemetry_reports").Scan(&count)
	if count != 0 {
		t.Fatal("expired reports remain")
	}
	state, _ := st.GetConnectionTrafficState(ctx, util.MustParse("00000000-0000-4000-8000-000000000001"))
	if state.ObservedRXBytes != 1 {
		t.Fatal("baseline expired")
	}
}
func TestRuntimeSegmentsAndUnknownRestartGap(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	at := time.Now().Add(-time.Hour).UnixMilli()
	for _, v := range []struct {
		run    string
		status string
		offset int64
	}{
		{"00000000-0000-4000-8000-000000000001", "active", 0}, {"00000000-0000-4000-8000-000000000001", "active", 20000}, {"00000000-0000-4000-8000-000000000001", "active", 40000}, {"00000000-0000-4000-8000-000000000001", "active", 60000},
		{"00000000-0000-4000-8000-000000000001", "active", 80000}, {"00000000-0000-4000-8000-000000000002", "active", 200000}, {"00000000-0000-4000-8000-000000000002", "failed", 220000},
	} {
		if err = st.ObserveRuntime(ctx, util.MustParse(v.run), v.status, at+v.offset); err != nil {
			t.Fatal(err)
		}
	}
	reports, err := st.ListTelemetryReports(ctx, time.Now().UnixMilli(), 100)
	if err != nil || len(reports) != 4 {
		t.Fatalf("%v %v", reports, err)
	}
	for _, r := range reports {
		var v commonproto.VPNState
		if err := proto.Unmarshal(r.Payload, &v); err != nil {
			t.Fatal(err)
		}
		if v.Status != "unknown" && v.FromMs < at+200000 && v.ToMs > at+80000 {
			t.Fatalf("invented healthy gap %+v", &v)
		}
	}
}
