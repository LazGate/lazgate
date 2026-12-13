package connections

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"time"
)

type ActivityStore interface {
	UserNodeInstanceStates(util.UUID) ([]model.NodeInstance, error)
	UserNodeRuntimes(util.UUID) ([]model.NodeRuntime, error)
	UserOnlineConnections(util.UUID) []model.NodeOnlineConnection
}

func Activity(store ActivityStore, userID util.UUID, items []model.ConnectionSummary, now time.Time) (map[util.UUID]int, int64, error) {
	connections := map[util.UUID]bool{}
	for _, item := range items {
		connection := item.Connection
		connections[connection.ID] = true
	}
	runtimes := map[util.UUID]model.NodeRuntime{}
	userRuntimes, err := store.UserNodeRuntimes(userID)
	if err != nil {
		return nil, 0, err
	}
	for _, runtime := range userRuntimes {
		runtimes[runtime.NodeInstanceID] = runtime
	}
	activeInstances := map[util.UUID]bool{}
	instances, err := store.UserNodeInstanceStates(userID)
	if err != nil {
		return nil, 0, err
	}
	for _, instance := range instances {
		if instance.Status == model.StatusActive {
			activeInstances[instance.ID] = true
		}
	}
	online := map[util.UUID]int{}
	var lastSeen int64
	for _, item := range store.UserOnlineConnections(userID) {
		if !connections[item.ConnectionID] {
			continue
		}
		if !item.LastSeenAt.IsZero() {
			lastSeen = max(lastSeen, item.LastSeenAt.UnixMilli())
		}
		runtime := runtimes[item.NodeInstanceID]
		if runtime.HeartbeatFresh(now) && activeInstances[item.NodeInstanceID] && runtime.AgentStatus == "online" && (runtime.ServiceStatus == "active" || runtime.ServiceStatus == "running") && item.Count > 0 && !item.LastSeenAt.Before(now.Add(-runtime.OnlineFreshness())) {
			online[item.ConnectionID] += item.Count
		}
	}
	return online, lastSeen, nil
}
