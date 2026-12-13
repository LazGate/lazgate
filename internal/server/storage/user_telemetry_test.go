package store

import (
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestUserTrafficTotalsIncludeDeletedConnections(t *testing.T) {
	st := openTargetSQLite(t)
	u := mustCreateUser(t, st, "totals-user")
	n := mustCreateNode(t, st, model.NodeTypeNativeHy2, "totals-node")
	instance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.3"})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Active", "Deleted"} {
		bundle, err := st.CreateConnectionBundle(testHysteriaBundle(u.ID, n.ID, name))
		if err != nil {
			t.Fatal(err)
		}
		id := bundle.Connection.ID
		for key, record := range map[string]model.UsageRecord{
			"old":   {ConnectionID: id, FromMS: 10, ToMS: 100, TXBytes: 10},
			"today": {ConnectionID: id, FromMS: 110, ToMS: 120, TXBytes: 3, RXBytes: 4},
		} {
			if _, _, err := st.ApplyUsageRecords(testUUID(id.String()+key), instance.ID, []model.UsageRecord{record}); err != nil {
				t.Fatal(err)
			}
		}
		if name == "Deleted" {
			deleted, err := st.UpdateConnectionDesiredStatus(id, model.ConnectionStatusDeleted)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.FinalizeConnectionsForAuthSnapshot(n.ID, u.ID, deleted.DesiredVersionMS); err != nil {
				t.Fatal(err)
			}
		}
	}
	check := func() {
		t.Helper()
		totals, err := st.UserTrafficTotals(100, 200)
		if err != nil || totals[u.ID].TodayBytes != 14 || totals[u.ID].AllTimeBytes != 34 {
			t.Fatalf("incorrect totals including deleted connection: %+v %v", totals, err)
		}
	}
	check()
	if _, err := st.db.Exec(`delete from usage_records where to_ms <= 100`); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestUserActivitySurvivesDisconnectAndOlderReports(t *testing.T) {
	st := openTargetSQLite(t)
	u := mustCreateUser(t, st, "activity-user")
	n := mustCreateNode(t, st, model.NodeTypeNativeHy2, "activity-node")
	instance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.1"})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := st.CreateConnectionBundle(testHysteriaBundle(u.ID, n.ID, "Phone"))
	if err != nil {
		t.Fatal(err)
	}
	for _, stamp := range []int64{200, 100} {
		err = st.UpsertNodeOnlineConnections(instance.ID, []model.NodeOnlineConnection{{ConnectionID: bundle.Connection.ID, NativeAuthID: "native", Count: 1, LastSeenAt: time.UnixMilli(stamp)}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := st.UpsertNodeOnlineConnections(instance.ID, nil); err != nil {
		t.Fatal(err)
	}
	if len(st.ListNodeOnlineConnections(instance.ID)) != 0 {
		t.Fatal("online list not cleared")
	}
	usage, err := st.UserTelemetry(u.ID, 0, 1000, false)
	if err != nil || usage.LastSeenMS != 200 {
		t.Fatalf("last activity lost or moved backwards: %+v %v", usage, err)
	}
}

func TestUserTrafficUsesAllConnectionsAndOnePeriod(t *testing.T) {
	st := openTargetSQLite(t)
	u := mustCreateUser(t, st, "traffic-user")
	other := mustCreateUser(t, st, "other-user")
	n := mustCreateNode(t, st, model.NodeTypeNativeHy2, "traffic-node")
	instance, err := st.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.2"})
	if err != nil {
		t.Fatal(err)
	}
	for i, userID := range []util.UUID{u.ID, u.ID, other.ID} {
		bundle, err := st.CreateConnectionBundle(testHysteriaBundle(userID, n.ID, string(rune('A'+i))))
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = st.ApplyUsageRecords(bundle.Connection.ID, instance.ID, []model.UsageRecord{{ConnectionID: bundle.Connection.ID, FromMS: 110, ToMS: 120, TXBytes: 3, RXBytes: 4}})
		if err != nil {
			t.Fatal(err)
		}
		_, _, err = st.ApplyUsageRecords(testUUID(bundle.Connection.ID.String()+"old"), instance.ID, []model.UsageRecord{{ConnectionID: bundle.Connection.ID, FromMS: 10, ToMS: 100, TXBytes: 900}})
		if err != nil {
			t.Fatal(err)
		}
	}
	usage, err := st.UserTelemetry(u.ID, 100, 200, false)
	if err != nil || usage.TXBytes != 6 || usage.RXBytes != 8 {
		t.Fatalf("unexpected totals: %+v %v", usage, err)
	}
	chart, err := st.UserTelemetry(u.ID, 100, 200, true)
	if err != nil || len(chart.Hourly) != 1 || chart.Hourly[0].TXBytes != 6 || chart.Hourly[0].RXBytes != 8 {
		t.Fatalf("chart differs from totals: %+v %v", chart, err)
	}
}

func TestClientTrafficScopeAndRetention(t *testing.T) {
	testClientTrafficScopeAndRetention(t, openTargetSQLite(t))
}
func testClientTrafficScopeAndRetention(t *testing.T, s *SQLStore) {
	if err := s.InitializeTelemetry(""); err != nil {
		t.Fatal(err)
	}
	n := mustCreateNode(t, s, model.NodeTypeNativeHy2, "client-node")
	inst, err := s.CreateNodeInstance(model.NodeInstance{NodeID: n.ID, Host: "192.0.2.9"})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC().Truncate(time.Hour)
	var owner util.UUID
	for i, name := range []string{"client-stats-owner", "client-stats-other"} {
		u := mustCreateUser(t, s, name)
		if i == 0 {
			owner = u.ID
		}
		for _, label := range []string{"phone", "tablet"} {
			b, err := s.CreateConnectionBundle(testHysteriaBundle(u.ID, n.ID, label))
			if err != nil {
				t.Fatal(err)
			}
			for _, offset := range []time.Duration{-time.Hour, 0, time.Minute, time.Hour} {
				from := start.Add(offset).UnixMilli()
				_, _, err = s.ApplyUsageRecords(util.New(), inst.ID, []model.UsageRecord{{ConnectionID: b.Connection.ID, FromMS: from, ToMS: from + 1000, TXBytes: 3, RXBytes: int64(7 + i)}})
				if err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	check := func() {
		points, err := s.ClientTraffic(t.Context(), owner, start.UnixMilli(), start.Add(time.Hour).UnixMilli(), 3600000)
		if err != nil || len(points) != 2 {
			t.Fatalf("traffic: %+v %v", points, err)
		}
		for _, p := range points {
			if p.RX != 14 || p.TX != 6 || p.Bucket != 0 || p.GroupID.IsZero() {
				t.Fatalf("wrong totals %+v", p)
			}
		}
	}
	check()
	drainTraffic(t, s, start.Add(2*time.Hour))
	check()
	cleanup := func(days int) {
		t.Helper()
		for range 100 {
			count, err := s.CleanupTelemetryBatch(t.Context(), start.Add(time.Duration(days)*24*time.Hour))
			if err != nil {
				t.Fatal(err)
			}
			if count == 0 {
				return
			}
		}
		t.Fatal("cleanup did not finish")
	}
	cleanup(16)
	check()
	cleanup(16)
	check()
	cleanup(32)
	if rows, err := s.ClientTraffic(t.Context(), owner, start.UnixMilli(), start.Add(time.Hour).UnixMilli(), 3600000); err != nil || len(rows) != 0 {
		t.Fatal(rows, err)
	}
}
