package hysteria

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	agentoperations "laz/internal/server/agent/operations"
	eventsvc "laz/internal/server/common/events"
	"laz/internal/server/common/model"
)

const (
	TypeHysteriaUninstallCleanup = StepTypeUninstallCleanup
)

type HysteriaUninstaller interface {
	SoftDeletePreparedNode(UninstallState) (model.Node, error)
	ExecuteHysteriaUninstallStep(context.Context, string, UninstallState) error
}

type HysteriaUninstallHandler struct {
	Uninstaller HysteriaUninstaller
}

type HysteriaUninstallPayload struct {
	OperationID util.UUID      `json:"operation_id"`
	State       UninstallState `json:"state"`
}

func NewHysteriaUninstallMessage(operationID util.UUID, state UninstallState) transportstore.Message {
	return newHysteriaRemovalMessage(operationID, state, TypeHysteriaUninstallCleanup, "hy2uninst")
}

func newHysteriaRemovalMessage(operationID util.UUID, state UninstallState, typ string, prefix string) transportstore.Message {
	raw, _ := json.Marshal(HysteriaUninstallPayload{OperationID: operationID, State: state})
	return transportstore.Message{
		ID:             agentoperations.NewMessageID(prefix),
		ActorID:        transportstore.ServerActorID,
		Type:           typ,
		Payload:        raw,
		Status:         transportstore.StatusPending,
		AvailableAt:    time.Now().UTC(),
		ExpirationBase: time.Now().UTC(),
	}
}

func (h HysteriaUninstallHandler) Handle(ctx context.Context, msg transportstore.Message) (agentoperations.Result, error) {
	var payload HysteriaUninstallPayload
	if err := json.Unmarshal(msg.Payload, &payload); err != nil {
		return agentoperations.Result{Status: transportstore.StatusFailed}, err
	}
	eventPrefix := "hysteria.uninstall"
	deletedNode, err := h.Uninstaller.SoftDeletePreparedNode(payload.State)
	if err != nil {
		return agentoperations.Result{
			Events:  []model.Event{hysteriaUninstallEvent(payload.OperationID, payload.State, eventPrefix+".failed", hysteriaRemovalMessage(false))},
			RetryAt: time.Now().UTC().Add(30 * time.Second),
		}, err
	}
	payload.State.Node = deletedNode

	if err := h.Uninstaller.ExecuteHysteriaUninstallStep(ctx, msg.Type, payload.State); err != nil {
		return agentoperations.Result{
			Events:  []model.Event{hysteriaUninstallEvent(payload.OperationID, payload.State, eventPrefix+".failed", hysteriaRemovalMessage(false))},
			RetryAt: time.Now().UTC().Add(30 * time.Second),
		}, err
	}
	return agentoperations.Result{
		Status: transportstore.StatusApplied,
		Events: []model.Event{hysteriaUninstallEvent(payload.OperationID, payload.State, eventPrefix+".done", hysteriaRemovalMessage(true))},
	}, nil
}

func hysteriaUninstallEvent(operationID util.UUID, state UninstallState, typ string, message string) model.Event {
	return model.Event{
		Topic:      eventsvc.AdminTopic(state.EventPrincipal),
		Type:       typ,
		EntityType: "node",
		EntityID:   state.NodeID,
		Message:    message,
		PayloadJSON: agentoperations.MustJSON(map[string]any{
			"operation_id": operationID,
			"status":       uninstallEventStatus(typ),
			"node_id":      state.NodeID,
			"node_name":    state.Node.Name,
		}),
	}
}

func uninstallEventStatus(typ string) string {
	if strings.HasSuffix(typ, ".done") {
		return "done"
	}
	return "failed"
}

func hysteriaRemovalMessage(done bool) string {
	if done {
		return "Удаление Hysteria2 VPS завершено."
	}
	return "Не удалось удалить Hysteria2 VPS."
}
