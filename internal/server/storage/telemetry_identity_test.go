package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestTelemetryIdentityAndPartialCleanup(t *testing.T) {
	testTelemetryIdentityAndPartialCleanup(t, openTargetSQLite(t))
}

func testTelemetryIdentityAndPartialCleanup(t *testing.T, s *SQLStore) {
	t.Helper()
	user := mustCreateUser(t, s, "partial-cleanup")
	node := mustCreateNode(t, s, model.NodeTypeNativeHy2, "partial-cleanup")
	a, err := s.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.81"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.82"})
	if err != nil {
		t.Fatal(err)
	}
	records := make([]model.UsageRecord, 502)
	for i := range records {
		c, e := s.CreateConnectionBundle(testHysteriaBundle(user.ID, node.ID, fmt.Sprintf("device-%d", i)))
		if e != nil {
			t.Fatal(e)
		}
		records[i] = model.UsageRecord{ConnectionID: c.Connection.ID, FromMS: 1, ToMS: 2, RXBytes: 10, TXBytes: 20}
	}
	request := testUUID("partial-same-id")
	for _, instance := range []util.UUID{a.ID, b.ID} {
		if _, duplicate, e := s.ApplyUsageRecords(request, instance, records); e != nil || duplicate {
			t.Fatal(duplicate, e)
		}
	}
	at := time.Now()
	// Only instance A is expired; one of its records must remain unaggregated.
	if _, err = s.exec(`update usage_records set received_at_ms=?, aggregated=true where node_instance_id=? and request_id=?`, at.Add(-15*24*time.Hour).UnixMilli(), a.ID, request); err != nil {
		t.Fatal(err)
	}
	if _, err = s.exec(`update usage_records set aggregated=false where node_instance_id=? and request_id=? and connection_id=?`, a.ID, request, records[0].ConnectionID); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CleanupTelemetryBatch(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	var remaining int
	if err = s.queryRow(`select count(*) from usage_records where node_instance_id=? and request_id=?`, a.ID, request).Scan(&remaining); err != nil || remaining != 2 {
		t.Fatalf("batch must delete exactly 500: remaining=%d err=%v", remaining, err)
	}
	checkACK := func() {
		t.Helper()
		totals, duplicate, e := s.ApplyUsageRecords(request, a.ID, records)
		if e != nil || !duplicate || len(totals) != len(records) {
			t.Fatalf("partial ACK: len=%d duplicate=%v err=%v", len(totals), duplicate, e)
		}
		for _, total := range totals {
			if total.RXBytes != 20 || total.TXBytes != 40 {
				t.Fatalf("duplicate counted: %+v", total)
			}
		}
	}
	checkACK()
	if _, err = s.CleanupTelemetryBatch(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	checkACK()
	if err = s.queryRow(`select count(*) from usage_records where node_instance_id=? and request_id=?`, a.ID, request).Scan(&remaining); err != nil || remaining != 1 {
		t.Fatal("unaggregated receipt removed", remaining, err)
	}
	if err = s.queryRow(`select count(*) from usage_records where node_instance_id=? and request_id=?`, b.ID, request).Scan(&remaining); err != nil || remaining != len(records) {
		t.Fatal("another instance removed", remaining, err)
	}

	foreignNode := mustCreateNode(t, s, model.NodeTypeNativeHy2, "foreign-cleanup")
	foreign, err := s.CreateConnectionBundle(testHysteriaBundle(user.ID, foreignNode.ID, "foreign"))
	if err != nil {
		t.Fatal(err)
	}
	foreignRecords := []model.UsageRecord{{ConnectionID: foreign.Connection.ID, RXBytes: 1}}
	if _, _, err = s.ApplyUsageRecords(request, a.ID, foreignRecords); err == nil {
		t.Fatal("duplicate accepted a foreign connection")
	}
	if _, err = s.UsageTotalsForConnections(a.ID, foreignRecords); err == nil {
		t.Fatal("cached ACK exposed foreign totals")
	}

	if _, err = s.exec(`update usage_records set aggregated=true where node_instance_id=? and request_id=?`, a.ID, request); err != nil {
		t.Fatal(err)
	}
	if _, err = s.CleanupTelemetryBatch(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	if _, duplicate, e := s.ApplyUsageRecords(request, a.ID, records); e != nil || duplicate {
		t.Fatal("expired deduplication receipt survived", duplicate, e)
	}

	state := model.NodeStatusInterval{ID: request, NodeInstanceID: a.ID, AgentInstallationID: testUUID("agent-a"), Status: "active", StartedAtMS: at.Add(-time.Minute).UnixMilli(), EndedAtMS: at.UnixMilli()}
	if err = s.ApplyVPNState(state); err != nil {
		t.Fatal(err)
	}
	state.NodeInstanceID = b.ID
	state.AgentInstallationID = testUUID("agent-b")
	if err = s.ApplyVPNState(state); err != nil {
		t.Fatal("cross-instance VPN ID conflict", err)
	}
	if err = s.ApplyVPNState(state); err != nil {
		t.Fatal("VPN replay failed", err)
	}
	state.Status = "inactive"
	if err = s.ApplyVPNState(state); err == nil {
		t.Fatal("changed VPN report accepted")
	}
	// Mature history is mostly aggregated; tiny fixtures legitimately favor a
	// sequential scan in PostgreSQL and cannot guard this production query plan.
	if _, err = s.exec(`with recursive nums(n) as (select 1 union all select n+1 from nums where n<20000) insert into usage_records(request_id,connection_id,node_instance_id,from_ms,to_ms,received_at_ms,tx_bytes,rx_bytes,aggregated) select `+testSQLUUID(s)+`,?,?,1,2,?,1,1,true from nums`, records[0].ConnectionID, a.ID, at.UnixMilli()); err != nil {
		t.Fatal(err)
	}
	if _, err = s.exec("ANALYZE usage_records"); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		query string
		args  []any
		index string
	}{
		{usageRetentionCandidates, []any{int64(1), 500}, "usage_records_retention"},
		{usageAggregationCandidates, []any{500}, "usage_records_unaggregated"},
	} {
		prefix := "EXPLAIN "
		if s.dialect == "sqlite" {
			prefix = "EXPLAIN QUERY PLAN "
		}
		rows, e := s.query(prefix+tc.query, tc.args...)
		if e != nil {
			t.Fatal(e)
		}
		var plan strings.Builder
		for rows.Next() {
			var detail string
			if s.dialect == "sqlite" {
				var a, b, c int
				e = rows.Scan(&a, &b, &c, &detail)
			} else {
				e = rows.Scan(&detail)
			}
			if e != nil {
				rows.Close()
				t.Fatal(e)
			}
			plan.WriteString(detail + "\n")
		}
		e = rows.Err()
		rows.Close()
		if e != nil {
			t.Fatal(e)
		}
		t.Logf("%s plan:\n%s", s.dialect, plan.String())
		usesPendingIndex := tc.index == "usage_records_unaggregated" && strings.Contains(plan.String(), "usage_records_pending_time")
		if !strings.Contains(plan.String(), tc.index) && !usesPendingIndex {
			t.Fatalf("candidate query lost index %s:\n%s", tc.index, plan.String())
		}
	}
}
