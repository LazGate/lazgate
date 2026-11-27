package admin

import (
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type seriesTestStore struct{ statusTestStore }

type transitTestStore struct{ seriesTestStore }

func (s transitTestStore) DashboardTraffic(a, b int64, c, d string, n int) ([]model.DashboardUsage, error) {
	rows, err := s.seriesTestStore.DashboardTraffic(a, b, c, d, n)
	rows[0].UserID = testID("a")
	rows[1].UserID = testID("b")
	rows[1].Transit = true
	return rows, err
}
func TestTransitTrafficIsSeparateFromUserTotal(t *testing.T) {
	now := time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)
	s := transitTestStore{seriesTestStore{statusTestStore{now: now}}}
	r, err := NewForTest(s, func() time.Time { return now }).Build(Request{Section: "traffic", FromMS: now.Add(-time.Hour).UnixMilli(), ToMS: now.UnixMilli()})
	if err != nil {
		t.Fatal(err)
	}
	var regular, transit int64
	for _, b := range r.TrafficOverTime {
		regular += b.TotalBytes
	}
	for _, b := range r.TransitOverTime {
		transit += b.TotalBytes
	}
	if regular != 30 || transit != 70 {
		t.Fatal("traffic counted twice", regular, transit)
	}
	rows := userTrafficRows(map[util.UUID]trafficAgg{testID("c-one"): {total: 70}}, []model.User{{ID: testID("b"), System: true}}, []model.Connection{{ID: testID("c-one"), UserID: testID("b")}}, nil, 10)
	if len(rows) != 0 {
		t.Fatal("system user appears in ranking", rows)
	}
}

func TestRangeCrossingRetainedDetailUsesMonthlyBuckets(t *testing.T) {
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	result, err := NewForTest(seriesTestStore{statusTestStore{now: now}}, func() time.Time { return now }).Build(Request{
		Section: "traffic", FromMS: now.Add(-35 * 24 * time.Hour).UnixMilli(),
		ToMS: now.Add(-25 * 24 * time.Hour).UnixMilli(), Bucket: "day",
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Range.Bucket != "month" {
		t.Fatalf("expired detail must use retained monthly data: %+v", result.Range)
	}
}

func (s seriesTestStore) DashboardTraffic(int64, int64, string, string, int) ([]model.DashboardUsage, error) {
	return []model.DashboardUsage{
		{UsageRecord: model.UsageRecord{NodeInstanceID: testID("i-one"), ConnectionID: testID("c-one"), FromMS: s.now.Add(-30 * time.Minute).UnixMilli(), ToMS: s.now.UnixMilli(), RXBytes: 10, TXBytes: 20}},
		{UsageRecord: model.UsageRecord{NodeInstanceID: testID("i-two"), ConnectionID: testID("c-two"), FromMS: s.now.Add(-30 * time.Minute).UnixMilli(), ToMS: s.now.UnixMilli(), RXBytes: 30, TXBytes: 40}},
	}, nil
}
func (s seriesTestStore) ListNodeStatusIntervals(int64, int64) []model.NodeStatusInterval { return nil }

func TestNodeTrafficSeriesUseCommonBucketsAndSeparateTotals(t *testing.T) {
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, time.UTC)
	result, err := NewForTest(seriesTestStore{statusTestStore{now: now}}, func() time.Time { return now }).Build(Request{FromMS: now.Add(-2 * time.Hour).UnixMilli(), ToMS: now.UnixMilli(), Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.NodeTrafficSeries) != 2 {
		t.Fatalf("series must not be limited by rankings: %+v", result.NodeTrafficSeries)
	}
	totals := map[util.UUID]int64{}
	for _, series := range result.NodeTrafficSeries {
		if len(series.Buckets) != len(result.TrafficOverTime) {
			t.Fatal("different axis lengths")
		}
		for i, bucket := range series.Buckets {
			if bucket.BucketStartMS != result.TrafficOverTime[i].BucketStartMS {
				t.Fatal("unaligned buckets")
			}
			totals[series.NodeID] += bucket.TotalBytes
		}
	}
	if totals[testID("one")] != 30 || totals[testID("two")] != 70 {
		t.Fatalf("incorrect server totals: %+v", totals)
	}
}

func TestUserTrafficRowsAggregateUsersBeforeLimiting(t *testing.T) {
	users := []model.User{{ID: testID("a"), DisplayName: "Alice"}, {ID: testID("b"), Username: "bob"}}
	connections := []model.Connection{
		{ID: testID("a1"), UserID: testID("a")}, {ID: testID("a2"), UserID: testID("a")},
		{ID: testID("a3"), UserID: testID("a")}, {ID: testID("b1"), UserID: testID("b")},
	}
	traffic := map[util.UUID]trafficAgg{
		testID("a1"): {rx: 30, tx: 40, total: 70},
		testID("a2"): {rx: 50, tx: 10, total: 60},
		testID("b1"): {rx: 90, tx: 10, total: 100},
	}
	// An online connection without traffic in the selected period still makes its user online.
	online := map[onlineKey][]model.NodeOnlineConnection{onlineKey{connectionID: testID("a3")}: {{ConnectionID: testID("a3")}}}
	rows := userTrafficRows(traffic, users, connections, online, 1)
	if len(rows) != 1 || rows[0].UserID != testID("a") || rows[0].DisplayName != "Alice" || rows[0].TrafficBytes != 130 || rows[0].RXBytes != 80 || rows[0].TXBytes != 50 || !rows[0].Online {
		t.Fatalf("unexpected top user: %+v", rows)
	}
	rows = userTrafficRows(traffic, users, connections, online, 10)
	if len(rows) != 2 || rows[1].DisplayName != "bob" || rows[1].Online {
		t.Fatalf("unexpected user rows: %+v", rows)
	}
}
