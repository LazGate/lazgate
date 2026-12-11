package operations

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	cp "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	agentcommon "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
	"time"
)

const ApplyAgentSettings = "agent.settings.apply"
const AgentSettingsCommandLifetime = 48 * time.Hour

type AgentSettingsDeliveryStore interface {
	PendingAgentSettings() ([]model.PendingAgentSettings, error)
	MarkAgentSettingsScheduled(util.UUID, uint64) error
	MarkAgentSettingsApplied(util.UUID, uint64) error
}
type AgentSettingsJournal interface {
	EnqueueAgentSettings(context.Context, queue.Message, model.PendingAgentSettings) error
}
type AgentSettingsHandler struct {
	Journal    AgentSettingsJournal
	Store      AgentSettingsDeliveryStore
	Queue      queue.Store
	Requesters map[model.NodeType]agentcommon.AgentSettingsRequester
}

func (h AgentSettingsHandler) CompleteWithoutDelivery(ctx context.Context, msg queue.Message) error {
	var p model.PendingAgentSettings
	if err := json.Unmarshal(msg.Payload, &p); err != nil {
		return err
	}
	return h.Store.MarkAgentSettingsApplied(p.InstallationID, p.Settings.Revision)
}

// Called by the existing operation worker. A deterministic ID closes the cross-DB
// crash window; the main-DB revision remains pending until enqueue succeeds.
func (h AgentSettingsHandler) Reconcile(ctx context.Context) error {
	pending, err := h.Store.PendingAgentSettings()
	if err != nil {
		return err
	}
	for _, p := range pending {
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		now := time.Now().UTC()
		msg := queue.Message{ID: p.InstallationID.Derive(fmt.Sprintf("agent.settings/%d", p.Settings.Revision)), ActorID: queue.ServerActorID, Type: ApplyAgentSettings, Payload: raw, Status: queue.StatusPending, AvailableAt: now, ExpirationBase: now}
		if h.Journal != nil {
			err = h.Journal.EnqueueAgentSettings(ctx, msg, p)
		} else {
			err = h.Queue.EnqueueIfAbsent(ctx, msg)
		}
		if err != nil {
			return err
		}
		if err = h.Store.MarkAgentSettingsScheduled(p.InstallationID, p.Settings.Revision); err != nil {
			return err
		}
	}
	return nil
}
func (h AgentSettingsHandler) Handle(ctx context.Context, msg queue.Message) (Result, error) {
	var p model.PendingAgentSettings
	if err := json.Unmarshal(msg.Payload, &p); err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: "Не удалось прочитать настройки статистики и проверки состояния VPN"}, nil
	}
	if err := protocol.ValidateAgentSettings(p.Settings); err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: agentSettingsPublicError(err.Error())}, nil
	}
	requester := h.Requesters[p.NodeType]
	if requester == nil {
		return Result{Status: queue.StatusFailed, PublicReason: "Протокол управления VPN-сервером не поддерживается"}, nil
	}
	requestCtx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	response, err := requester.RequestAgentSettings(requestCtx, p.NodeID, msg.ID, &cp.ApplyAgentSettings{InstallationId: protocol.ToProtoUUID(p.InstallationID), Settings: p.Settings, ExpiresAtMs: msg.Deadline.UnixMilli()})
	if err != nil {
		return Result{}, err
	}
	ack := response.GetAgentSettingsResult()
	if response.GetType() != "agent_settings_result" || protocol.UUIDValue(response.GetRequestId()) != msg.ID || ack == nil {
		return Result{}, errors.New("invalid agent settings acknowledgement")
	}
	if ack.Status != "applied" || ack.AppliedRevision != p.Settings.Revision {
		if ack.Status == "expired" {
			return Result{Status: queue.StatusExpired, PublicReason: "Срок доставки настроек на VPN-сервер истёк"}, nil
		}
		return Result{Status: queue.StatusFailed, PublicReason: agentSettingsPublicError(ack.Error)}, nil
	}
	if err = h.Store.MarkAgentSettingsApplied(p.InstallationID, ack.AppliedRevision); err != nil {
		return Result{}, err
	}
	return Result{ConfigurationEvidence: map[string]any{"applied": agentConfiguration(p)}, Status: queue.StatusApplied}, nil
}

func agentSettingsPublicError(reason string) string {
	switch reason {
	case "context deadline exceeded":
		return "Истекло время применения настроек на VPN-сервере"
	case "context canceled":
		return "Применение настроек на VPN-сервере прервано"
	case "missing agent settings command":
		return "В команде отсутствуют настройки"
	case "agent installation does not match":
		return "Команда предназначена для другой установки VPN-сервера"
	case "agent settings command expired":
		return "Срок доставки настроек на VPN-сервер истёк"
	case "agent settings handler unavailable":
		return "VPN-сервер не поддерживает применение этих настроек"
	case "agent settings storage unavailable", "cannot read saved agent settings":
		return "Не удалось прочитать сохранённые настройки на VPN-сервере"
	case "cannot save agent settings":
		return "Не удалось сохранить настройки на VPN-сервере"
	case "agent settings outbox unavailable", "cannot update telemetry outbox expiry":
		return "Не удалось обновить сроки доставки статистики на VPN-сервере"
	case "stale agent settings revision":
		return "На VPN-сервере уже сохранены более новые настройки"
	case "conflicting agent settings revision":
		return "Полученные настройки конфликтуют с сохранённой редакцией"
	case "agent settings require a positive revision and telemetry group":
		return "В настройках отсутствует редакция или параметры статистики"
	case "invalid agent settings: retention 1–365 days, intervals 5–3600 seconds":
		return "Срок хранения должен быть от 1 до 365 дней, интервалы — от 5 до 3600 секунд"
	default:
		return "Не удалось применить настройки статистики и проверки состояния VPN"
	}
}
