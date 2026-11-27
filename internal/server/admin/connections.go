package admin

import (
	"context"

	"laz/internal/common/util"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
)

type UserAccessStore interface {
	GetUser(util.UUID) (model.User, error)
	UpdateUserStatus(util.UUID, model.UserStatus) (model.User, error)
	UserConnections(util.UUID) ([]model.ConnectionSummary, error)
}
type UserAccessResult struct {
	User        model.User
	Connections []UserConnectionChange
	Successes   int
}
type UserConnectionChange struct {
	ConnectionID util.UUID
	NodeID       util.UUID
	Connection   model.Connection
	Status       string
	Err          error
}

func ChangeUserAccess(ctx context.Context, st UserAccessStore, manager *connections.Service, userID util.UUID, status model.UserStatus, remoteStatus string) (UserAccessResult, error) {
	user, err := st.UpdateUserStatus(userID, status)
	if err != nil {
		return UserAccessResult{}, err
	}
	items, err := st.UserConnections(userID)
	if err != nil {
		return UserAccessResult{}, err
	}
	connectionStatus := model.ConnectionStatusActive
	if status == model.UserStatusHeld {
		connectionStatus = model.ConnectionStatusHeld
	}
	result := UserAccessResult{User: user, Connections: []UserConnectionChange{}}
	for _, item := range items {
		if item.Connection.DesiredStatus == model.ConnectionStatusDeleted {
			continue
		}
		updated, err := manager.SetConnectionStatus(ctx, item.Connection, item.Node, connectionStatus, remoteStatus)
		change := UserConnectionChange{ConnectionID: item.Connection.ID, NodeID: item.Node.ID, Connection: updated, Status: "updated", Err: err}
		if err != nil {
			change.Status = "error"
		} else {
			result.Successes++
		}
		result.Connections = append(result.Connections, change)
	}
	return result, nil
}
func DeleteUser(ctx context.Context, st UserAccessStore, manager *connections.Service, userID util.UUID) (UserAccessResult, error) {
	user, err := st.GetUser(userID)
	if err != nil {
		return UserAccessResult{}, err
	}
	items, err := st.UserConnections(userID)
	if err != nil {
		return UserAccessResult{}, err
	}
	result := UserAccessResult{User: user, Connections: []UserConnectionChange{}}
	for _, item := range items {
		if item.Connection.DesiredStatus == model.ConnectionStatusDeleted {
			continue
		}
		updated, err := manager.DeleteConnection(ctx, item.Connection, item.Node)
		change := UserConnectionChange{ConnectionID: item.Connection.ID, NodeID: item.Node.ID, Connection: updated, Status: "deleted", Err: err}
		if err != nil {
			change.Status = "error"
		} else {
			result.Successes++
		}
		result.Connections = append(result.Connections, change)
	}
	if result.Successes == len(result.Connections) {
		result.User, err = st.UpdateUserStatus(userID, model.UserStatusDeleted)
		if err != nil {
			return UserAccessResult{}, err
		}
	}
	return result, nil
}
