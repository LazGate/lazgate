package web

import (
	"net/http"
	"strings"

	"laz/internal/common/util"
	adminsvc "laz/internal/server/admin"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

func (a *App) setAccessRemoteStatus(w http.ResponseWriter, r *http.Request, connectionID util.UUID, localStatus model.ConnectionStatus, remoteStatus string) {
	connection, node, ok := a.getAccessAndNode(w, connectionID)
	if !ok {
		return
	}
	updated, err := a.connections.SetConnectionStatus(r.Context(), connection, node, localStatus, remoteStatus)
	if err != nil {
		writeConnectionError(w, err)
		return
	}
	a.recordAudit(r, auditsvc.Event{
		Action:     accessStatusAction(localStatus),
		EntityType: "connection",
		EntityID:   updated.ID,
		Details:    map[string]any{"user_id": updated.UserID, "node_id": updated.NodeID, "desired_status": updated.DesiredStatus},
	})
	httpx.JSON(w, http.StatusOK, ConnectionItem(updated))
}

func (a *App) deleteRemoteAccess(w http.ResponseWriter, r *http.Request, connectionID util.UUID) {
	connection, node, ok := a.getAccessAndNode(w, connectionID)
	if !ok {
		return
	}
	updated, err := a.connections.DeleteConnection(r.Context(), connection, node)
	if err != nil {
		writeConnectionError(w, err)
		return
	}
	a.recordAudit(r, auditsvc.Event{
		Action:     "connections.delete",
		EntityType: "connection",
		EntityID:   updated.ID,
		Details:    map[string]any{"user_id": updated.UserID, "node_id": updated.NodeID},
	})
	httpx.JSON(w, http.StatusOK, ConnectionItem(updated))
}

func (a *App) setUserRemoteStatus(w http.ResponseWriter, r *http.Request, userID util.UUID, localStatus model.UserStatus, remoteStatus string) {
	result, err := adminsvc.ChangeUserAccess(r.Context(), a.store, a.connections, userID, localStatus, remoteStatus)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	user, successes := result.User, result.Successes
	results := userConnectionChanges(result.Connections)
	status := http.StatusOK
	if successes != len(results) {
		status = http.StatusMultiStatus
	}
	a.recordAudit(r, auditsvc.Event{
		Action:     userStatusAction(localStatus),
		EntityType: "user",
		EntityID:   user.ID,
		Details:    map[string]any{"status": user.Status, "result_count": len(results), "successes": successes},
	})
	httpx.JSON(w, status, map[string]any{
		"user":    UserItem(user),
		"results": results,
	})
}

func (a *App) deleteRemoteUser(w http.ResponseWriter, r *http.Request, userID util.UUID) {
	result, err := adminsvc.DeleteUser(r.Context(), a.store, a.connections, userID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	user, successes := result.User, result.Successes
	results := userConnectionChanges(result.Connections)
	status := http.StatusOK
	if successes != len(results) {
		status = http.StatusMultiStatus
	}
	a.recordAudit(r, auditsvc.Event{
		Action:     "users.delete",
		EntityType: "user",
		EntityID:   user.ID,
		Details:    map[string]any{"result_count": len(results), "successes": successes, "status": user.Status},
	})
	httpx.JSON(w, status, map[string]any{
		"user":    UserItem(user),
		"results": results,
	})
}

func (a *App) getAccessAndNode(w http.ResponseWriter, connectionID util.UUID) (model.Connection, model.Node, bool) {
	connection, err := a.store.GetConnection(connectionID)
	if err != nil {
		httpx.StoreError(w, err)
		return model.Connection{}, model.Node{}, false
	}
	node, err := a.store.GetNode(connection.NodeID)
	if err != nil {
		httpx.StoreError(w, err)
		return model.Connection{}, model.Node{}, false
	}
	return connection, node, true
}

func writeConnectionError(w http.ResponseWriter, err error) {
	if strings.HasPrefix(err.Error(), "unsupported") {
		httpx.Error(w, http.StatusBadRequest, "unsupported operation")
		return
	}
	httpx.PrivateError(w, http.StatusBadGateway, "remote operation failed", err)
}

func accessStatusAction(status model.ConnectionStatus) string {
	if status == model.ConnectionStatusHeld {
		return "connections.hold"
	}
	return "connections.resume"
}

func userStatusAction(status model.UserStatus) string {
	if status == model.UserStatusHeld {
		return "users.hold"
	}
	return "users.resume"
}

func userConnectionChanges(changes []adminsvc.UserConnectionChange) []map[string]any {
	results := make([]map[string]any, 0, len(changes))
	for _, change := range changes {
		item := map[string]any{"connection_id": change.ConnectionID, "node_id": change.NodeID, "status": change.Status}
		if change.Err != nil {
			item["error_id"] = httpx.LogError(http.StatusBadGateway, change.Err)
		} else {
			item["connection"] = ConnectionItem(change.Connection)
		}
		results = append(results, item)
	}
	return results
}
