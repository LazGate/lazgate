package hysteria

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/provisioning"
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
	ExecuteHysteriaUninstallStep(context.Context, string, UninstallState) error
}

type HysteriaUninstallHandler struct {
	Uninstaller   HysteriaUninstaller
	CheckRemoval  func(context.Context, util.UUID, util.UUID, cascade.Removal) error
	FinishRemoval func(context.Context, util.UUID, util.UUID, cascade.Removal) error
	ReleaseDDNS   func(context.Context, util.UUID) error
}

type HysteriaUninstallPayload struct {
	Removal     *cascade.Removal `json:"removal,omitempty"`
	OperationID util.UUID        `json:"operation_id"`
	State       UninstallState   `json:"state"`
}

func NewHysteriaUninstallMessage(operationID util.UUID, state UninstallState) transportstore.Message {
	return newHysteriaRemovalMessage(operationID, state, TypeHysteriaUninstallCleanup, "hy2uninst", nil)
}

// Only a confirmed removal from the server card authorizes de-registration.
func NewVPNRemovalMessage(operationID util.UUID, state UninstallState, plan cascade.Removal) transportstore.Message {
	return newHysteriaRemovalMessage(operationID, state, TypeHysteriaUninstallCleanup, "remove", &plan)
}

func NewUninstallAdoptionMessage(operationID util.UUID, state UninstallState) transportstore.Message {
	return newHysteriaRemovalMessage(operationID, state, StepTypeUninstallAdopt, "adopt", nil)
}

func newHysteriaRemovalMessage(operationID util.UUID, state UninstallState, typ string, prefix string, removal *cascade.Removal) transportstore.Message {
	raw, _ := json.Marshal(HysteriaUninstallPayload{Removal: removal, OperationID: operationID, State: state})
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
	failure := hysteriaRemovalMessage(false)
	if msg.Type == StepTypeUninstallAdopt {
		failure = "Не удалось подтвердить происхождение установки. Удаление не выполнялось."
	}

	if payload.Removal != nil {
		if msg.Type != StepTypeUninstallCleanup || h.CheckRemoval == nil || h.FinishRemoval == nil || payload.State.InstallationID.IsZero() || payload.State.NodeID.IsZero() {
			return agentoperations.Result{Status: transportstore.StatusFailed}, errors.New("invalid VPN removal request")
		}
		if err := h.CheckRemoval(ctx, payload.State.NodeID, payload.State.InstallationID, *payload.Removal); err != nil {
			return agentoperations.Result{Status: transportstore.StatusFailed, PublicReason: err.Error()}, nil
		}
	}
	if err := h.Uninstaller.ExecuteHysteriaUninstallStep(ctx, msg.Type, payload.State); err != nil {
		if errors.Is(err, provisioning.ErrCleanupIntervention) {
			return agentoperations.Result{Status: transportstore.StatusFailed, PublicReason: err.Error(), KeepOperationLock: true}, nil
		}
		if errors.Is(err, provisioning.ErrScriptArgumentLimit) {
			return agentoperations.Result{Status: transportstore.StatusFailed, PublicReason: "Команда очистки превышает ограничение ОС на размер аргументов. Требуется исправление исполнителя; автоматический повтор той же команды не поможет."}, nil
		}
		return agentoperations.Result{
			Events:  []model.Event{hysteriaUninstallEvent(payload.OperationID, payload.State, eventPrefix+".failed", failure)},
			RetryAt: time.Now().UTC().Add(30 * time.Second),
		}, err
	}
	if msg.Type == StepTypeUninstallAdopt {
		return agentoperations.Result{Status: transportstore.StatusApplied, Events: []model.Event{hysteriaUninstallEvent(payload.OperationID, payload.State, eventPrefix+".done", "Установка принята в механизм очистки. Удаление не выполнялось.")}}, nil
	}
	success := hysteriaRemovalMessage(true)
	if payload.Removal != nil {
		if err := h.FinishRemoval(ctx, payload.State.NodeID, payload.State.InstallationID, *payload.Removal); err != nil {
			if errors.Is(err, agentoperations.ErrCascadePending) {
				return agentoperations.Result{Status: transportstore.StatusPending, RetryAt: time.Now().Add(5 * time.Second), PublicReason: "Ожидание подтверждения отзыва подключения на выходном сервере."}, nil
			}
			return agentoperations.Result{}, err
		}
		success = "VPN удалён. Сервер снят с регистрации в панели."
	} else if err := h.releaseReservation(ctx, msg.Type, payload.State.NodeID); err != nil {
		return agentoperations.Result{}, err
	}
	return agentoperations.Result{
		Status:                transportstore.StatusApplied,
		ConfigurationEvidence: map[string]any{"vps_cleanup": payload.State.InstallationID, "remove_registration": payload.Removal != nil},
		Events:                []model.Event{hysteriaUninstallEvent(payload.OperationID, payload.State, eventPrefix+".done", success)},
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
		return "Очистка VPN на VPS завершена. Регистрация ноды сохранена."
	}
	return "Не удалось очистить VPN на VPS. Регистрация ноды сохранена."
}

func (h HysteriaUninstallHandler) releaseReservation(ctx context.Context, step string, node util.UUID) error {
	if step != StepTypeUninstallCleanup || h.ReleaseDDNS == nil {
		return nil
	}
	return h.ReleaseDDNS(ctx, node)
}

func (h HysteriaUninstallHandler) CompleteWithoutDelivery(ctx context.Context, msg transportstore.Message) error {
	var payload HysteriaUninstallPayload
	if err := json.Unmarshal(msg.Payload, &payload); err != nil {
		return err
	}
	return h.releaseReservation(ctx, msg.Type, payload.State.NodeID)
}
