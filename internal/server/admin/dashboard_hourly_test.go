package admin

import (
	"testing"
	"time"

	"laz/internal/server/common/model"
)

func TestHourlyTrafficFillsGapsAndKeepsPartialHours(t *testing.T) {
	hour := time.Hour.Milliseconds()
	buckets := HourlyTrafficInLocation([]model.UsageRecord{
		{FromMS: hour, RXBytes: 12, TXBytes: 34},
		{FromMS: 3 * hour, RXBytes: 56, TXBytes: 78},
	}, hour, 3*hour+hour/2, time.UTC)
	if len(buckets) != 3 || buckets[0].BucketStartMS != hour || buckets[1].TotalBytes != 0 || buckets[2].TotalBytes != 134 {
		t.Fatalf("unexpected hourly graph: %+v", buckets)
	}
	var total int64
	for _, bucket := range buckets {
		total += bucket.TotalBytes
	}
	if total != 180 {
		t.Fatalf("graph lost traffic: %d", total)
	}
}

func TestHourlyTrafficStartsAtLocalMidnight(t *testing.T) {
	location, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 1, 0, 0, 0, 0, location)
	buckets := HourlyTrafficInLocation([]model.UsageRecord{{FromMS: start.UnixMilli(), RXBytes: 100}}, start.UnixMilli(), start.Add(2*time.Hour).UnixMilli(), location)
	if len(buckets) != 2 || buckets[0].BucketStartMS != start.UnixMilli() || buckets[0].RXBytes != 100 {
		t.Fatalf("incorrect local calendar buckets: %+v", buckets)
	}
}
