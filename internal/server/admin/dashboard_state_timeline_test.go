package admin

import (
	"reflect"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestStateTimelineCoversWindowWithoutInventingUptime(t *testing.T) {
	intervals := []model.NodeStatusInterval{
		{StartedAtMS: 20, EndedAtMS: 80, Status: "online"},
	}
	got := stateTimeline(0, 100, intervals, []DowntimeInterval{{StartMS: 40, EndMS: 60}}, util.UUID{}, 90)
	want := []StateInterval{{0, 20, "unknown"}, {20, 40, "online"}, {40, 60, "offline"}, {60, 80, "online"}, {80, 90, "unknown"}, {90, 100, "future"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}

func TestStateTimelineStaleHeartbeatOverridesOpenOnlineInterval(t *testing.T) {
	now := time.Unix(1000, 0)
	runtime := model.NodeRuntime{AgentInstallationID: testID("agent"), LastHeartbeatAt: now.Add(-2 * time.Minute)}
	from := now.Add(-5 * time.Minute).UnixMilli()
	window := NodeDowntimeWindow(from, now.Add(time.Minute).UnixMilli(), []model.NodeStatusInterval{{AgentInstallationID: testID("agent"), StartedAtMS: from, Status: "online"}}, runtime, testID("agent"), now)
	if len(window.States) != 3 || window.States[0].State != "online" || window.States[1].State != "offline" || window.States[2].State != "future" {
		t.Fatalf("unexpected states: %+v", window.States)
	}
	if window.States[1].StartMS != runtime.LastHeartbeatAt.Add(defaultFreshness).UnixMilli() {
		t.Fatal("incorrect offline boundary")
	}
}

func TestVPNObservationsDoNotInferFailureFromStaleAgent(t *testing.T) {
	now := time.Unix(1000, 0)
	runtime := model.NodeRuntime{AgentInstallationID: testID("a"), LastHeartbeatAt: now.Add(-2 * time.Minute)}
	from := now.Add(-5 * time.Minute).UnixMilli()
	window := NodeDowntimeWindow(from, now.UnixMilli(), []model.NodeStatusInterval{{AgentInstallationID: testID("a"), StartedAtMS: from, Status: "online", VPNObserved: true}}, runtime, testID("a"), now)
	if len(window.Intervals) != 0 || len(window.States) != 2 || window.States[1].State != "unknown" {
		t.Fatalf("%+v", window)
	}
}
