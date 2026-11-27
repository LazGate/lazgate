package admin

import (
	"laz/internal/common/util"
	"testing"
	"time"

	"laz/internal/server/common/model"
)

type sectionStore struct {
	statusTestStore
	calls map[string]bool
}

func (s sectionStore) ListNodes() []model.Node {
	s.calls["nodes"] = true
	return s.statusTestStore.ListNodes()
}
func (s sectionStore) ListNodeInstanceStates() ([]model.NodeInstance, error) {
	s.calls["instances"] = true
	return s.statusTestStore.ListNodeInstanceStates()
}
func (s sectionStore) ListUsers() []model.User             { s.calls["users"] = true; return nil }
func (s sectionStore) ListConnections() []model.Connection { s.calls["connections"] = true; return nil }
func (s sectionStore) DashboardTraffic(int64, int64, string, string, int) ([]model.DashboardUsage, error) {
	s.calls["usage"] = true
	return nil, nil
}
func (s sectionStore) TrafficUserMetadata([]util.UUID) ([]model.User, []model.Connection, error) {
	s.calls["users"] = true
	s.calls["connections"] = true
	return nil, nil, nil
}
func (s sectionStore) UsersOnlineConnections([]util.UUID) []model.NodeOnlineConnection {
	s.calls["online"] = true
	return nil
}
func (s sectionStore) ListNodeStatusIntervals(int64, int64) []model.NodeStatusInterval {
	s.calls["intervals"] = true
	return nil
}
func (s sectionStore) ListNodeRuntimes() []model.NodeRuntime { s.calls["runtime"] = true; return nil }
func (s sectionStore) ListAllNodeOnlineConnections() []model.NodeOnlineConnection {
	s.calls["online"] = true
	return nil
}

func TestSectionsReadOnlyRequiredData(t *testing.T) {
	for section, expected := range map[string][]string{
		"summary":         {"nodes", "instances", "runtime", "online", "usage", "intervals"},
		"traffic":         {"usage"},
		"traffic-servers": {"nodes", "instances", "usage"},
		"servers":         {"nodes", "instances", "runtime", "usage", "intervals"},
		"downtime":        {"nodes", "instances", "runtime", "intervals"},
		"top":             {"runtime", "online", "usage", "users", "connections"},
		"online":          {"nodes", "instances", "runtime", "online", "users", "connections"},
	} {
		t.Run(section, func(t *testing.T) {
			st := sectionStore{calls: map[string]bool{}}
			NewForTest(st, time.Now).Build(Request{Section: section})
			if len(st.calls) != len(expected) {
				t.Fatalf("unexpected reads: %v, want %v", st.calls, expected)
			}
			for _, name := range expected {
				if !st.calls[name] {
					t.Fatalf("missing read: %s", name)
				}
			}
		})
	}
}
