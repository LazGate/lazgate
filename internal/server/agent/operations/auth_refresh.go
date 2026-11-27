package operations

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	eventsvc "laz/internal/server/common/events"
	"laz/internal/server/common/model"
)

const TypeNodeAuthRefresh = "node.auth.refresh"

type AuthRefresher interface {
	RefreshAuthApplied(context.Context, util.UUID, util.UUID) (int64, error)
}
type AuthRefresherFunc func(context.Context, util.UUID, util.UUID) (int64, error)

func (f AuthRefresherFunc) RefreshAuthApplied(ctx context.Context, nodeID util.UUID, userID util.UUID) (int64, error) {
	return f(ctx, nodeID, userID)
}

type AuthStore interface {
	FinalizeConnectionsForAuthSnapshot(nodeID util.UUID, userID util.UUID, appliedSnapshotVersionMS int64) ([]model.Connection, error)
	GetUser(id util.UUID) (model.User, error)
	GetNode(id util.UUID) (model.Node, error)
}
type AuthRefreshHandler struct {
	Store     AuthStore
	Refresher AuthRefresher
}
type AuthRefreshPayload struct {
	Initiator         util.UUID `json:"initiator,omitempty"`
	NodeID            util.UUID `json:"node_id"`
	UserID            util.UUID `json:"user_id"`
	SnapshotVersionMS int64     `json:"snapshot_version_ms"`
}

func NewAuthRefreshMessage(payload AuthRefreshPayload) transportstore.Message {
	raw, _ := json.Marshal(payload)
	return transportstore.Message{ID: NewMessageID("auth"), ActorID: transportstore.ServerActorID, Type: TypeNodeAuthRefresh, Payload: raw, Status: transportstore.StatusPending, AvailableAt: time.Now().UTC(), ExpirationBase: time.Now().UTC()}
}

func (h AuthRefreshHandler) CompleteWithoutDelivery(ctx context.Context, msg transportstore.Message) error {
	var payload AuthRefreshPayload
	if err := json.Unmarshal(msg.Payload, &payload); err != nil {
		return err
	}
	_, err := h.Store.FinalizeConnectionsForAuthSnapshot(payload.NodeID, payload.UserID, payload.SnapshotVersionMS)
	return err
}

func (h AuthRefreshHandler) Handle(ctx context.Context, msg transportstore.Message) (Result, error) {
	var payload AuthRefreshPayload
	if err := json.Unmarshal(msg.Payload, &payload); err != nil {
		return Result{Status: transportstore.StatusFailed}, err
	}
	applied, err := h.Refresher.RefreshAuthApplied(ctx, payload.NodeID, payload.UserID)
	if err != nil {
		return Result{RetryAt: time.Now().UTC().Add(15 * time.Second)}, err
	}
	finalized, err := h.Store.FinalizeConnectionsForAuthSnapshot(payload.NodeID, payload.UserID, applied)
	if err != nil {
		return Result{RetryAt: time.Now().UTC().Add(15 * time.Second)}, err
	}
	userLabel, nodeLabel := h.userEventLabel(payload.UserID), h.nodeEventLabel(payload.NodeID)
	events := make([]model.Event, 0, len(finalized)*2)
	for _, connection := range finalized {
		action := connectionAppliedAction(connection.AppliedStatus)
		message := fmt.Sprintf("Подключение %s для %s %s на %s.", connection.Name, userLabel, action.AdminVerb, nodeLabel)
		data := map[string]any{"node_id": payload.NodeID, "node_name": nodeLabel, "user_id": payload.UserID, "user_name": userLabel, "connection_id": connection.ID, "connection_name": connection.Name, "desired_status": connection.DesiredStatus, "applied_status": connection.AppliedStatus, "applied_version_ms": connection.AppliedVersionMS, "action": action.Name}
		if !payload.Initiator.IsZero() {
			events = append(events, model.Event{Topic: eventsvc.AdminTopic(payload.Initiator), Type: "connection.applied", EntityType: "connection", EntityID: connection.ID, Message: message, PayloadJSON: MustJSON(data)})
		}
		events = append(events,
			model.Event{Topic: eventsvc.ClientTopic(payload.UserID), Type: "connection.applied", EntityType: "connection", EntityID: connection.ID, Message: "Подключение " + connection.Name + " " + action.ClientVerb + ".", PayloadJSON: MustJSON(data)},
		)
	}
	out, _ := json.Marshal(map[string]any{"applied_snapshot_version_ms": applied, "finalized": len(finalized)})
	result := Result{Status: transportstore.StatusApplied, Output: out, Events: events}
	if applied < payload.SnapshotVersionMS {
		result.Status = transportstore.StatusPending
		result.RetryAt = time.Now().UTC().Add(15 * time.Second)
	}
	return result, nil
}

type connectionAction struct {
	Name       string
	AdminVerb  string
	ClientVerb string
}

func connectionAppliedAction(status model.ConnectionStatus) connectionAction {
	switch status {
	case model.ConnectionStatusActive:
		return connectionAction{"active", "активировано", "активировано"}
	case model.ConnectionStatusHeld:
		return connectionAction{"held", "заблокировано", "заблокировано"}
	case model.ConnectionStatusDeleted:
		return connectionAction{"deleted", "удалено", "удалено"}
	default:
		return connectionAction{"updated", "обновлено", "обновлено"}
	}
}
func (h AuthRefreshHandler) userEventLabel(id util.UUID) string {
	v, err := h.Store.GetUser(id)
	if err != nil {
		return id.String()
	}
	if s := strings.TrimSpace(v.DisplayName); s != "" {
		return s
	}
	if s := strings.TrimSpace(v.Username); s != "" {
		return s
	}
	return id.String()
}
func (h AuthRefreshHandler) nodeEventLabel(id util.UUID) string {
	v, err := h.Store.GetNode(id)
	if err != nil {
		return id.String()
	}
	if s := strings.TrimSpace(v.Name); s != "" {
		return s
	}
	return id.String()
}
