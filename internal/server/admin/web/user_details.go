package web

import (
	"net/http"
	"strconv"
	"time"

	"laz/internal/common/util"
	dashboardsvc "laz/internal/server/admin"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

type userConnectionView struct {
	ID       util.UUID              `json:"id"`
	Name     string                 `json:"name"`
	NodeID   util.UUID              `json:"node_id"`
	NodeName string                 `json:"node_name"`
	Protocol model.Protocol         `json:"protocol"`
	Access   model.ConnectionStatus `json:"access"`
	Pending  bool                   `json:"pending"`
	ErrorID  util.UUID              `json:"error_id,omitzero"`
	Sessions int                    `json:"sessions"`
}

func (a *App) userDetailsSection(w http.ResponseWriter, r *http.Request, userID util.UUID, section string) {
	user, err := a.store.GetUser(userID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	now := time.Now().UTC()
	day, _ := a.calendarDay(now)
	from := day.UnixMilli()
	if raw := r.URL.Query().Get("from_ms"); raw != "" {
		value, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || value < 0 || value > now.UnixMilli() || now.UnixMilli()-value > (26*time.Hour).Milliseconds() {
			httpx.Error(w, http.StatusBadRequest, "invalid traffic period")
			return
		}
		from = value
	}
	if section == "traffic" {
		usage, err := a.store.UserTelemetry(userID, from, now.UnixMilli(), true)
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"traffic_over_time": dashboardsvc.HourlyTrafficInLocation(usage.Hourly, from, now.UnixMilli(), a.timezoneLocation())})
		return
	}
	connections := map[util.UUID]bool{}
	items, err := a.store.UserConnections(userID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	for _, item := range items {
		connection := item.Connection
		connections[connection.ID] = true
	}
	runtimes := map[util.UUID]model.NodeRuntime{}
	userRuntimes, err := a.store.UserNodeRuntimes(userID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	for _, runtime := range userRuntimes {
		runtimes[runtime.NodeInstanceID] = dashboardsvc.CurrentRuntime(runtime, now)
	}
	activeInstances := map[util.UUID]bool{}
	instances, err := a.store.UserNodeInstanceStates(userID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	for _, instance := range instances {
		if instance.Status == model.StatusActive {
			activeInstances[instance.ID] = true
		}
	}
	online := map[util.UUID]int{}
	var lastSeen int64
	for _, item := range a.store.UserOnlineConnections(userID) {
		if !connections[item.ConnectionID] {
			continue
		}
		if !item.LastSeenAt.IsZero() {
			lastSeen = max(lastSeen, item.LastSeenAt.UnixMilli())
		}
		runtime := runtimes[item.NodeInstanceID]
		if activeInstances[item.NodeInstanceID] && runtime.AgentStatus == "online" && (runtime.ServiceStatus == "active" || runtime.ServiceStatus == "running") && item.Count > 0 && !item.LastSeenAt.Before(now.Add(-runtime.OnlineFreshness())) {
			online[item.ConnectionID] += item.Count
		}
	}
	if section == "connections" {
		rows := make([]userConnectionView, 0, len(items))
		for _, item := range items {
			c := item.Connection
			if user.Status != model.UserStatusDeleted && c.DesiredStatus == model.ConnectionStatusDeleted && !c.Pending() {
				continue
			}
			rows = append(rows, userConnectionView{ID: c.ID, Name: c.Name, NodeID: c.NodeID, NodeName: item.Node.Name, Protocol: c.Protocol, Access: c.DesiredStatus, Pending: c.Pending(), ErrorID: c.LastErrorID, Sessions: online[c.ID]})
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"connections": rows})
		return
	}
	usage, err := a.store.UserTelemetry(userID, from, now.UnixMilli(), false)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	response := map[string]any{"user": UserItem(user), "online": len(online) > 0, "active_connections": len(online), "last_seen_ms": max(lastSeen, usage.LastSeenMS), "totals": map[string]any{"tx_bytes": usage.TXBytes, "rx_bytes": usage.RXBytes, "total_bytes": usage.TXBytes + usage.RXBytes}}
	if user.System {
		links := []map[string]any{}
		if st, ok := a.store.(cascade.Store); ok {
			state, e := st.CascadeState(r.Context())
			if e != nil {
				httpx.StoreError(w, e)
				return
			}
			for _, l := range state.Links {
				if l.UserID == userID {
					for _, m := range state.Memberships {
						if m.LinkID == l.ID {
							_, e := a.store.GetNode(m.NodeID)
							if e == nil {
								links = append(links, map[string]any{"id": m.ID, "name": m.Name, "exit_id": l.ExitNodeID})
							}
						}
					}
				}
			}
		}
		response["cascades"] = links
	}
	httpx.JSON(w, http.StatusOK, response)
}
