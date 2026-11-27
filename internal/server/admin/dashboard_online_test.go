package admin

import (
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestOnlineRowsKeepUnknownNativeIdentitiesSeparate(t *testing.T) {
	rows := onlineUserRows(map[onlineKey][]model.NodeOnlineConnection{
		onlineKey{nativeAuthID: "one"}: {{NodeInstanceID: testID("instance"), NativeAuthID: "one", Count: 1, LastSeenAt: time.Now()}},
		onlineKey{nativeAuthID: "two"}: {{NodeInstanceID: testID("instance"), NativeAuthID: "two", Count: 2, LastSeenAt: time.Now()}},
	}, nil, nil, map[util.UUID]util.UUID{testID("instance"): testID("node")}, 100)
	if len(rows) != 2 {
		t.Fatalf("rows %+v", rows)
	}
	for _, row := range rows {
		if !row.ConnectionID.IsZero() || len(row.NativeAuthIDs) != 1 || row.DisplayName != "Неизвестное подключение" {
			t.Fatalf("row %+v", row)
		}
	}
}

func TestOnlineSnapshotUsesCollectionCadence(t *testing.T) {
	now := time.Now()
	instance := util.New()
	rt := model.NodeRuntime{NodeInstanceID: instance, AgentInstallationID: util.New(), AgentStatus: "online", ServiceStatus: "active", LastHeartbeatAt: now, HeartbeatIntervalSeconds: 20, CollectionIntervalSeconds: 300}
	items := []model.NodeOnlineConnection{{NodeInstanceID: instance, ConnectionID: util.New(), Count: 1, LastSeenAt: now.Add(-299 * time.Second)}}
	s := &Dashboard{}
	if got := s.currentOnline(items, map[util.UUID]model.NodeRuntime{instance: rt}, now); len(got) != 1 {
		t.Fatal("snapshot disappeared before next collection")
	}
	rt.LastHeartbeatAt = now.Add(-61 * time.Second)
	if got := s.currentOnline(items, map[util.UUID]model.NodeRuntime{instance: rt}, now); len(got) != 0 {
		t.Fatal("offline agent retained online connections")
	}
}
