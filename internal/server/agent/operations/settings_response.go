package operations

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	commonproto "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/diagnostics"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
)

type SettingsProtocol interface {
	PrepareFirewall(context.Context, SettingsUpdate) (string, error)
	Matches(SettingsUpdate) bool
	PrepareNetwork(*SettingsUpdate, bool) (string, error)
	Apply(context.Context, util.UUID, SettingsUpdate, bool) (string, error)
	Publish(SettingsUpdate) (string, error)
}

func NewSettingsUpdateHandler(adapters ...SettingsProtocol) SettingsUpdateHandler {
	return SettingsUpdateHandler{
		Firewall: func(ctx context.Context, p SettingsUpdate) (string, error) {
			for _, adapter := range adapters {
				if adapter.Matches(p) {
					return adapter.PrepareFirewall(ctx, p)
				}
			}
			return "В операции отсутствуют настройки VPN", nil
		},
		ConfigureNetwork: func(p *SettingsUpdate, enabled bool) (string, error) {
			for _, a := range adapters {
				if a.Matches(*p) {
					return a.PrepareNetwork(p, enabled)
				}
			}
			return "В операции отсутствуют настройки VPN", nil
		},
		Apply: func(ctx context.Context, id util.UUID, p SettingsUpdate, rollback bool) (string, error) {
			for _, a := range adapters {
				if a.Matches(p) {
					return a.Apply(ctx, id, p, rollback)
				}
			}
			return "В операции отсутствуют настройки VPN", nil
		},
		VPNRecovery: func(ctx context.Context, p SettingsUpdate, action string) (string, error) {
			for _, a := range adapters {
				if a.Matches(p) {
					if host, ok := a.(interface {
						SettingsRecovery(context.Context, SettingsUpdate, string) (string, error)
					}); ok {
						return host.SettingsRecovery(ctx, p, action)
					}
					break
				}
			}
			return "absent", nil
		},
		Finish: func(ctx context.Context, p SettingsUpdate, rollback bool) error {
			for _, a := range adapters {
				if a.Matches(p) {
					if finisher, ok := a.(interface {
						FinishSettings(context.Context, SettingsUpdate, bool) error
					}); ok {
						return finisher.FinishSettings(ctx, p, rollback)
					}
					break
				}
			}
			return nil
		},
		Publish: func(p SettingsUpdate) (string, error) {
			for _, a := range adapters {
				if a.Matches(p) {
					return a.Publish(p)
				}
			}
			return "В операции отсутствуют настройки VPN", nil
		},
	}
}
func ValidateSettingsResponse(response *commonproto.AgentMessage, requestID util.UUID, p SettingsUpdate) (string, error) {
	result := response.GetServerConfigApplyResult()
	nodeID, nodeErr := protocol.FromProtoUUID(result.GetNodeId())
	correlationID, correlationErr := protocol.FromProtoUUID(result.GetCorrelationId())
	if nodeErr != nil || correlationErr != nil || nodeID != p.NodeID || correlationID != requestID {
		return "", errors.New("invalid settings acknowledgement")
	}
	if result.GetStatus() == "applied" || result.GetStatus() == "ok" {
		return "", nil
	}
	slog.Error("VPN settings step failed", "operation_id", p.OperationID, "request_id", requestID, "error", diagnostics.Text(result.GetError()))
	return settingsFailureMessage(result), nil
}
func settingsFailureMessage(result *commonproto.ServerConfigApplyResult) string {
	failure := result.GetFailure()
	if failure == nil {
		return settingsFailureReason(result.GetError())
	}
	phase := map[commonproto.ServerConfigFailure_Phase]string{
		commonproto.ServerConfigFailure_VALIDATE:        "Проверка параметров",
		commonproto.ServerConfigFailure_READ_CURRENT:    "Чтение действующей конфигурации",
		commonproto.ServerConfigFailure_TLS:             "Проверка TLS",
		commonproto.ServerConfigFailure_PREPARE_FILES:   "Подготовка файлов маскировки",
		commonproto.ServerConfigFailure_WRITE_CONFIG:    "Запись конфигурации VPN",
		commonproto.ServerConfigFailure_APPLY_INTERFACE: "Настройка интерфейса AmneziaWG",
		commonproto.ServerConfigFailure_APPLY_NETWORK:   "Настройка IP-адреса и firewall/NAT",
		commonproto.ServerConfigFailure_SAVE_RUNTIME:    "Сохранение состояния интерфейса",
		commonproto.ServerConfigFailure_SAVE_BOOT:       "Сохранение конфигурации запуска",
		commonproto.ServerConfigFailure_RESTART:         "Перезапуск VPN",
		commonproto.ServerConfigFailure_VERIFY:          "Проверка работы VPN",
		commonproto.ServerConfigFailure_RESTORE:         "Восстановление предыдущей конфигурации",
	}[failure.GetPhase()]
	if phase == "" {
		phase = "Применение настроек VPN"
	}
	port := failure.GetUdpPort()
	var reason string
	switch failure.GetCause() {
	case commonproto.ServerConfigFailure_PORT_IN_USE:
		reason = "UDP-порт уже занят. Выберите другой порт"
		if port > 0 && port <= 65535 {
			reason = fmt.Sprintf("UDP-порт %d уже занят. Выберите другой порт", port)
		}
	case commonproto.ServerConfigFailure_PERMISSION_DENIED:
		reason = "У агента недостаточно прав для этого действия"
	case commonproto.ServerConfigFailure_INVALID_PARAMETERS:
		reason = "VPN отклонил параметры. Проверьте значения на этом этапе"
	case commonproto.ServerConfigFailure_TLS_HOST_MISMATCH:
		reason = "TLS-сертификат не покрывает публичный домен. Проверьте домен и сертификат"
	case commonproto.ServerConfigFailure_TIMEOUT:
		reason = "Истекло время ожидания ответа"
	default:
		reason = "Не удалось завершить этап"
		if failure.GetPhase() == commonproto.ServerConfigFailure_VERIFY && port > 0 && port <= 65535 {
			reason = fmt.Sprintf("Не подтверждено прослушивание UDP-порта %d", port)
		}
	}
	return phase + ": " + reason
}

func settingsFailureReason(detail string) string {
	for _, item := range []struct {
		match  string
		reason string
	}{
		{"address already in use", "Порт уже занят"},
		{"not covered by the local tls certificate", "TLS-сертификат не покрывает публичный домен"},
		{"did not become healthy", "Hysteria2 не прошла проверку после перезапуска"},
		{"hysteria restart failed", "Не удалось перезапустить Hysteria2"},
		{"rollback failed", "Не удалось восстановить предыдущую конфигурацию"},
		{"cannot stage", "Не удалось подготовить файл конфигурации"},
		{"cannot replace", "Не удалось заменить файл конфигурации"},
		{"permission denied", "Агенту не хватает прав для изменения конфигурации"},
		{"awg-quick config", "Не удалось обновить конфигурацию запуска AmneziaWG"},
		{"runtime listen port verification failed", "AmneziaWG не слушает на заданном UDP-порту после применения"},
		{"invalid argument", "VPN отклонил параметры конфигурации"},
		{"set amneziawg interface parameters", "Не удалось изменить параметры интерфейса AmneziaWG"},
		{"apply amneziawg host network", "Не удалось применить адрес или правила firewall/NAT AmneziaWG"},
		{"persist amneziawg interface snapshot", "Не удалось сохранить состояние интерфейса AmneziaWG"},
		{"persist amneziawg boot configuration", "Не удалось сохранить конфигурацию запуска AmneziaWG"},
	} {
		if strings.Contains(strings.ToLower(detail), item.match) {
			return item.reason
		}
	}
	return "Применение настроек VPN: агент не передал распознаваемую причину ошибки"
}
