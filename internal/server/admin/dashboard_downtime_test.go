package admin

import (
	"reflect"
	"testing"
	"time"

	"laz/internal/server/common/model"
)

func TestDowntimeTimelineMergesCurrentOutage(t *testing.T) {
	now := time.Unix(3600, 0)
	ms := func(ago time.Duration) int64 { return now.Add(-ago).UnixMilli() }
	intervals := []model.NodeStatusInterval{
		{Status: "offline", StartedAtMS: ms(10 * time.Minute), EndedAtMS: ms(9 * time.Minute)},
		{Status: "offline", AgentInstallationID: testID("old"), StartedAtMS: ms(8 * time.Minute)},
		{Status: "online", StartedAtMS: ms(5 * time.Minute), EndedAtMS: ms(2 * time.Minute)},
		{Status: "degraded", AgentInstallationID: testID("current"), StartedAtMS: ms(2 * time.Minute)},
	}
	runtime := model.NodeRuntime{LastHeartbeatAt: now.Add(-defaultFreshness - time.Minute)}
	want := []DowntimeInterval{
		{StartMS: ms(10 * time.Minute), EndMS: ms(9 * time.Minute)},
		{StartMS: ms(2 * time.Minute), EndMS: ms(0), Ongoing: true},
	}
	if got := DowntimeTimeline(intervals, runtime, testID("current"), now); !reflect.DeepEqual(got, want) {
		t.Fatalf("timeline = %+v, want %+v", got, want)
	}
}

func TestNodeDowntimeWindow(t *testing.T) {
	now := time.UnixMilli(10_000)
	intervals := []model.NodeStatusInterval{
		{Status: "online", StartedAtMS: 1000, EndedAtMS: 2000},
		{Status: "offline", StartedAtMS: 2000, EndedAtMS: 4000},
		{Status: "online", StartedAtMS: 4000, AgentInstallationID: testID("current")},
	}
	for _, tt := range []struct {
		from, to int64
		observed bool
		count    int
	}{
		{0, 1000, false, 0},
		{1000, 2000, true, 0},
		{2500, 3000, true, 1},
		{4000, 5000, true, 0},
	} {
		got := NodeDowntimeWindow(tt.from, tt.to, intervals, model.NodeRuntime{}, testID("current"), now)
		if got.FromMS != tt.from || got.ToMS != tt.to || got.Observed != tt.observed || len(got.Intervals) != tt.count {
			t.Fatalf("window %d–%d = %+v", tt.from, tt.to, got)
		}
		if tt.count > 0 && (got.Intervals[0].StartMS != 2000 || got.Intervals[0].EndMS != 4000) {
			t.Fatalf("window lost original outage times: %+v", got.Intervals[0])
		}
	}
}
