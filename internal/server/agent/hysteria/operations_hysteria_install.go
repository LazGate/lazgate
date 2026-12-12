package hysteria

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/diagnostics"
	"laz/internal/server/agent/provisioning"
	"log/slog"
	"strings"
	"time"

	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/hysteria/native"
	agentoperations "laz/internal/server/agent/operations"
	"laz/internal/server/common/ddns"
	eventsvc "laz/internal/server/common/events"
	"laz/internal/server/common/model"
)

type HysteriaInstaller interface {
	ExecuteHysteriaStep(context.Context, string, InstallState) (StepResult, error)
}

type HysteriaInstallHandler struct {
	Installer HysteriaInstaller
}

type HysteriaInstallPayload struct {
	OperationID util.UUID    `json:"operation_id"`
	State       InstallState `json:"state"`
}

func NewHysteriaInstallMessage(operationID util.UUID, state InstallState) transportstore.Message {
	first := StepTypeInstallDetect
	if state.Input.DDNS != nil {
		first = StepTypeAddresses
	}
	raw, _ := json.Marshal(HysteriaInstallPayload{OperationID: operationID, State: state})
	return transportstore.Message{
		ID:             agentoperations.NewMessageID("hy2inst"),
		ActorID:        transportstore.ServerActorID,
		Type:           first,
		Payload:        raw,
		Status:         transportstore.StatusPending,
		AvailableAt:    time.Now().UTC(),
		ExpirationBase: time.Now().UTC(),
	}
}

func (h HysteriaInstallHandler) Handle(ctx context.Context, msg transportstore.Message) (agentoperations.Result, error) {
	var payload HysteriaInstallPayload
	if err := json.Unmarshal(msg.Payload, &payload); err != nil {
		return agentoperations.Result{Status: transportstore.StatusFailed}, err
	}
	stepResult, err := h.Installer.ExecuteHysteriaStep(ctx, msg.Type, payload.State)
	if result, ok := agentoperations.CertificateWait(err); ok {
		return result, nil
	}
	if result, ok := agentoperations.DNSProviderWait(err); ok {
		return result, err
	}
	if errors.Is(err, ddns.ErrDNSPending) {
		return agentoperations.Result{RetryAt: time.Now().Add(15 * time.Second), PublicReason: err.Error()}, err
	}
	if err != nil {
		if ctx.Err() != nil {
			return agentoperations.Result{RetryAt: time.Now().Add(5 * time.Second)}, ctx.Err()
		}
		reason := hysteriaInstallFailure(msg.Type, err.Error()) + ": " + diagnostics.Text(err.Error(), payload.State.PrivateKey, payload.State.NodeKeyPEM, payload.State.StatsSecret, payload.State.ObfsPassword)
		if errors.Is(err, provisioning.ErrSSHTrust) {
			reason = "SSH_HOST_KEY_UNTRUSTED"
		}
		stepResult.Step.Message = reason
		slog.Error("Hysteria2 installation step failed", "operation_id", payload.OperationID, "step", msg.Type, "reason", reason)
		return agentoperations.Result{
			Status:       transportstore.StatusFailed,
			PublicReason: reason,
			Events:       []model.Event{hysteriaStepEvent(payload.OperationID, payload.State.EventPrincipal, stepResult.Step, "hysteria.install.step.failed")},
		}, nil
	}
	events := []model.Event{hysteriaStepEvent(payload.OperationID, payload.State.EventPrincipal, stepResult.Step, "hysteria.install.step.applied")}
	if stepResult.Done {
		events = append(events, hysteriaDoneEvent(payload.OperationID, stepResult.State))
		out, _ := json.Marshal(publicHysteriaDonePayload(payload.OperationID, stepResult.State))
		return agentoperations.Result{Status: transportstore.StatusApplied, Output: out, Events: events}, nil
	}
	nextType := nextInstallStep(msg.Type)
	if nextType == StepTypeDNSWait && stepResult.State.Input.DDNS == nil {
		nextType = StepTypeUFWCertificate
	}
	nextRaw, _ := json.Marshal(HysteriaInstallPayload{OperationID: payload.OperationID, State: stepResult.State})
	next := transportstore.Message{
		ID:             agentoperations.NewMessageID("hy2inst"),
		ActorID:        transportstore.ServerActorID,
		Type:           nextType,
		Payload:        nextRaw,
		Status:         transportstore.StatusPending,
		AvailableAt:    time.Now().UTC(),
		ExpirationBase: time.Now().UTC(),
	}
	var evidence map[string]any
	if msg.Type == StepTypeAddresses && stepResult.State.Input.DDNS != nil {
		evidence = map[string]any{"resolved_addresses": agentoperations.DNSConfiguration(stepResult.State.Input.DDNS)}
	}
	if msg.Type == StepTypeWriteConfig && stepResult.State.OutgoingIPv6Enabled != nil {
		evidence = map[string]any{"outgoing_ipv6": *stepResult.State.OutgoingIPv6Enabled, "service": stepResult.State.ServiceName}
	}
	if stepResult.Confirmed != nil {
		evidence = map[string]any{"installed": agentoperations.ProtocolConfiguration(stepResult.Confirmed, nil, nil)}
	}
	if msg.Type == StepTypeDNSWait && stepResult.State.Input.DDNS != nil {
		evidence = map[string]any{"ddns": agentoperations.DNSConfiguration(stepResult.State.Input.DDNS)}
	}
	return agentoperations.Result{ConfigurationEvidence: evidence, Status: transportstore.StatusApplied, Next: []transportstore.Message{next}, Events: events}, nil
}

func hysteriaInstallFailure(step string, detail string) string {
	if strings.HasPrefix(detail, "DDNS:") {
		return detail
	}
	switch native.ClassifyFailure(detail) {
	case native.FailureAddressInUse:
		return "Порт уже занят"
	case native.FailurePermission:
		return "Недостаточно прав для выполнения команды на сервере"
	case native.FailureConnectionRefused:
		return "Сервер отклонил сетевое подключение"
	case native.FailureCertificate:
		return "Не удалось выпустить или проверить TLS-сертификат"
	}
	switch step {
	case StepTypeInstallDetect:
		return "Не удалось установить или обнаружить Hysteria2"
	case StepTypeWriteConfig:
		return "Не удалось записать конфигурацию Hysteria2"
	case StepTypeRegisterNode:
		return "Не удалось зарегистрировать сервер в панели"
	case StepTypeInstallAgent:
		return "Не удалось установить агент Hysteria2"
	case StepTypeStartService:
		return "Не удалось запустить Hysteria2"
	case StepTypeVerify:
		return "Hysteria2 не прошла проверку готовности"
	case StepTypeWaitAgent:
		return "Агент Hysteria2 не подключился к панели"
	default:
		return "Не удалось завершить установку Hysteria2"
	}
}

func hysteriaStepEvent(operationID util.UUID, principal util.UUID, step Step, typ string) model.Event {
	status := step.Status
	if typ == "hysteria.install.step.failed" {
		status = StepFailed
	}
	return model.Event{
		Topic:      eventsvc.AdminTopic(principal),
		Type:       typ,
		EntityType: "hysteria_install",
		EntityID:   operationID,
		Message:    step.Name + ": " + localizedStepStatus(status),
		PayloadJSON: agentoperations.MustJSON(map[string]any{
			"operation_id": operationID,
			"step_type":    step.Type,
			"step":         step.Name,
			"status":       status,
			"status_text":  localizedStepStatus(status),
			"message":      step.Message,
		}),
	}
}

func localizedStepStatus(status StepStatus) string {
	switch status {
	case StepPending:
		return "ожидает"
	case StepRunning:
		return "выполняется"
	case StepOK:
		return "готово"
	case StepFailed:
		return "ошибка"
	default:
		return string(status)
	}
}

func hysteriaDoneEvent(operationID util.UUID, state InstallState) model.Event {
	payload := publicHysteriaDonePayload(operationID, state)
	return model.Event{
		Topic:       eventsvc.AdminTopic(state.EventPrincipal),
		Type:        "hysteria.install.done",
		EntityType:  "node",
		EntityID:    state.Node.ID,
		Message:     "Сервер Hysteria2 VPS готов.",
		PayloadJSON: agentoperations.MustJSON(payload),
	}
}

func publicHysteriaDonePayload(operationID util.UUID, state InstallState) map[string]any {
	return map[string]any{
		"operation_id":     operationID,
		"status":           "done",
		"node":             agentoperations.PublicNode(state.Node),
		"public_domain":    state.PublicDomain,
		"hysteria_port":    state.Input.HysteriaPort,
		"service_name":     state.ServiceName,
		"generated_domain": state.GeneratedDomain,
	}
}

func (h HysteriaInstallHandler) HandleCancellation(ctx context.Context, msg transportstore.Message) (agentoperations.Result, error) {
	if msg.Type == StepTypeCertificate {
		var p HysteriaInstallPayload
		if err := json.Unmarshal(msg.Payload, &p); err != nil {
			return agentoperations.Result{}, err
		}
		if installer, ok := h.Installer.(interface {
			CancelCertificate(context.Context, InstallState) error
		}); ok {
			err := installer.CancelCertificate(provisioning.CancellationContext(ctx), p.State)
			if err != nil {
				return agentoperations.Result{Status: transportstore.StatusPending, RetryAt: time.Now().Add(15 * time.Second), PublicReason: "Waiting for certificate issuance before cancellation"}, err
			}
		}
	}
	var payload HysteriaInstallPayload
	if err := json.Unmarshal(msg.Payload, &payload); err != nil {
		return agentoperations.Result{}, err
	}
	if installer, ok := h.Installer.(interface {
		CancelStages(context.Context, InstallState) (bool, error)
	}); ok {
		running, err := installer.CancelStages(provisioning.CancellationContext(ctx), payload.State)
		if err != nil || running {
			return agentoperations.Result{Status: transportstore.StatusPending, RetryAt: time.Now().Add(10 * time.Second), PublicReason: "Waiting for remote stage to reach a safe cancellation point"}, err
		}
	}
	if installer, ok := h.Installer.(interface {
		CancelDNS(context.Context, InstallState) error
	}); ok {
		if err := installer.CancelDNS(ctx, payload.State); err != nil {
			return agentoperations.Result{}, err
		}
	}
	return agentoperations.Result{Status: transportstore.StatusFailed, OperationState: "cancelled", PublicReason: "Installation cancelled"}, nil
}
