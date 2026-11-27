package admin

import (
	"laz/internal/common/util"
	"testing"
	"time"

	"laz/internal/server/common/model"
)

type statusTestStore struct{ now time.Time }

func (s statusTestStore) ListNodes() []model.Node {
	return []model.Node{{ID: testID("one"), Status: model.StatusActive}, {ID: testID("two"), Status: model.StatusActive}, {ID: testID("deleted"), Status: model.StatusDeleted}}
}
func (s statusTestStore) TelemetryTimezone() string { return "UTC" }
func (s statusTestStore) ListNodeInstanceStates() ([]model.NodeInstance, error) {
	return []model.NodeInstance{{ID: testID("i-one"), NodeID: testID("one"), Status: model.StatusActive}, {ID: testID("i-two"), NodeID: testID("two"), Status: model.StatusActive}}, nil
}
func (s statusTestStore) ListUsers() []model.User { return nil }
func (s statusTestStore) ListConnections() []model.Connection {
	return []model.Connection{{ID: testID("c-one"), UserID: testID("same-user")}, {ID: testID("c-two"), UserID: testID("same-user")}}
}
func (s statusTestStore) DashboardTraffic(int64, int64, string, string, int) ([]model.DashboardUsage, error) {
	panic("status must not read traffic history")
}
func (s statusTestStore) TrafficUserMetadata([]util.UUID) ([]model.User, []model.Connection, error) {
	return s.ListUsers(), s.ListConnections(), nil
}
func (s statusTestStore) UsersOnlineConnections([]util.UUID) []model.NodeOnlineConnection {
	return s.ListAllNodeOnlineConnections()
}
func (s statusTestStore) ListNodeStatusIntervals(int64, int64) []model.NodeStatusInterval {
	panic("status must not read historical availability")
}
func (s statusTestStore) ListNodeRuntimes() []model.NodeRuntime {
	return []model.NodeRuntime{
		{NodeInstanceID: testID("i-one"), AgentInstallationID: testID("agent-one"), AgentStatus: "online", ServiceStatus: "active", LastHeartbeatAt: s.now},
		{NodeInstanceID: testID("i-two"), AgentInstallationID: testID("agent-two"), AgentStatus: "online", ServiceStatus: "inactive", LastHeartbeatAt: s.now},
	}
}
func (s statusTestStore) ListAllNodeOnlineConnections() []model.NodeOnlineConnection {
	return []model.NodeOnlineConnection{
		{NodeInstanceID: testID("i-one"), ConnectionID: testID("c-one"), NativeAuthID: "one", Count: 2, LastSeenAt: s.now},
		{NodeInstanceID: testID("i-one"), ConnectionID: testID("c-two"), NativeAuthID: "two", Count: 1, LastSeenAt: s.now},
		{NodeInstanceID: testID("i-one"), NativeAuthID: "unknown", Count: 1, LastSeenAt: s.now},
		{NodeInstanceID: testID("i-one"), ConnectionID: testID("stale"), LastSeenAt: s.now.Add(-10 * time.Minute)},
		{NodeInstanceID: testID("i-two"), ConnectionID: testID("inactive-vpn"), LastSeenAt: s.now},
	}
}

func TestCurrentStatusCountsConnectionsAndIgnoresHistory(t *testing.T) {
	now := time.Date(2026, 11, 6, 0, 0, 0, 0, time.UTC)
	status, err := NewForTest(statusTestStore{now: now}, func() time.Time { return now }).Status()
	if err != nil {
		t.Fatal(err)
	}
	if status.TotalNodes != 2 || status.OnlineNodes != 1 || status.OnlineConnections != 3 || status.UpdatedAtMS != now.UnixMilli() {
		t.Fatalf("unexpected current status: %+v", status)
	}
}

func TestCurrentRuntimeDoesNotPresentStaleHeartbeatAsOnline(t *testing.T) {
	now := time.Now()
	runtime := model.NodeRuntime{AgentInstallationID: testID("agent"), AgentStatus: "online", ServiceStatus: "active", LastHeartbeatAt: now}
	if got := CurrentRuntime(runtime, now.Add(defaultFreshness)); got != runtime {
		t.Fatalf("fresh runtime changed: %+v", got)
	}
	got := CurrentRuntime(runtime, now.Add(defaultFreshness+time.Second))
	if got.AgentStatus != "offline" || got.ServiceStatus != "unknown" || got.LastHeartbeatAt != runtime.LastHeartbeatAt {
		t.Fatalf("incorrect stale runtime: %+v", got)
	}
}

func (s statusTestStore) GetApplicationSettings() (model.ApplicationSettings, error) {
	return (model.ApplicationSettings{}).WithTelemetryDefaults(), nil
}
