package store

import (
	"context"
	"testing"
	"time"

	"laz/internal/server/common/model"
)

func TestOnlineSnapshotRetention(t *testing.T) { testOnlineSnapshotRetention(t, openTargetSQLite(t)) }
func testOnlineSnapshotRetention(t *testing.T, s *SQLStore) {
	if err := s.InitializeTelemetry(""); err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	user := mustCreateUser(t, s, "online-retention")
	node := mustCreateNode(t, s, model.NodeTypeNativeHy2, "online-retention")
	instance, err := s.CreateNodeInstance(model.NodeInstance{NodeID: node.ID, Host: "192.0.2.42"})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := s.CreateConnectionBundle(testHysteriaBundle(user.ID, node.ID, "Phone"))
	if err != nil {
		t.Fatal(err)
	}
	snapshot := []model.NodeOnlineConnection{{ConnectionID: bundle.Connection.ID, NativeAuthID: "native", Count: 1, LastSeenAt: at.Add(-7 * 24 * time.Hour)}}
	if err := s.UpsertNodeOnlineConnections(instance.ID, snapshot); err != nil {
		t.Fatal(err)
	}
	// Agent timestamps do not decide the receipt's lifetime.
	drainTraffic(t, s, at.Add(time.Hour))
	if got := s.ListNodeOnlineConnections(instance.ID); len(got) != 1 {
		t.Fatal("fresh receipt lost")
	}
	if _, err := s.exec("update node_online_connections set received_at_ms=? where node_instance_id=?", at.Add(-48*time.Hour).UnixMilli(), instance.ID); err != nil {
		t.Fatal(err)
	}
	drainTraffic(t, s, at)
	if got := s.ListNodeOnlineConnections(instance.ID); len(got) != 0 {
		t.Fatal("expired snapshot retained")
	}
	var last int64
	if err := s.queryRow("select last_seen_ms from user_activity where user_id=?", user.ID).Scan(&last); err != nil || last != snapshot[0].LastSeenAt.UnixMilli() {
		t.Fatalf("last activity lost %d %v", last, err)
	}
	snapshot[0].LastSeenAt = at
	if err := s.UpsertNodeOnlineConnections(instance.ID, snapshot); err != nil {
		t.Fatal(err)
	}
	if _, err := s.CleanupTelemetryBatch(context.Background(), at); err != nil {
		t.Fatal(err)
	}
	if got := s.ListNodeOnlineConnections(instance.ID); len(got) != 1 {
		t.Fatal("new snapshot lost")
	}
}
