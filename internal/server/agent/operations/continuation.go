package operations

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
)

type ContinuationCapability struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}
type OperationAttempt struct {
	ConfirmedBy       map[string]int  `json:"confirmed_by,omitempty"`
	SourceOperationID util.UUID       `json:"source_operation_id,omitempty"`
	Configuration     *Configuration  `json:"configuration,omitempty"`
	Outcome           string          `json:"outcome,omitempty"`
	Confirmed         json.RawMessage `json:"confirmed,omitempty"`
	ID                util.UUID       `json:"id"`
	Number            int             `json:"number"`
	Initiator         util.UUID       `json:"initiator"`
	StartedAtMS       int64           `json:"started_at_ms"`
	Step              string          `json:"step"`
}

// ContinuationReason is an explicit adapter inventory, not arbitrary queue replay.
// Rollback is a separate command and never reinterpreted as forward continuation.
func ContinuationReason(kind, step string) string {
	if step == FinishOperationMarker {
		return ""
	}
	if kind == "cascade.reinstall" {
		if containsStep(CascadeReinstallSteps, step) {
			return ""
		}
		return ContinuationReason("cascade.update", step)
	}
	if strings.HasSuffix(kind, ".reinstall") {
		if step == ReinstallAccess || step == ReinstallCleanup || step == ReinstallVerify || step == ReinstallCascadePrepare || step == ReinstallCascadeApply {
			return ""
		}
		if strings.HasPrefix(step, ReinstallPrefix) {
			return ContinuationReason(strings.TrimSuffix(kind, ".reinstall")+".install", strings.TrimPrefix(step, ReinstallPrefix))
		}
	}
	switch kind {
	case FirewallTransitReconcile:
		if step == FirewallTransitReconcile {
			return ""
		}
	case "shoes.install", "hysteria2.install", "amneziawg.install", "masque.install":
		prefix := map[string]string{"shoes.install": "shoes.install.", "hysteria2.install": "hysteria.install.", "amneziawg.install": "awg.install.", "masque.install": "masque.install."}[kind]
		if IsInstallPreparation(step) || resumableInstallStep(prefix, step) {
			return ""
		}
		return "У старой установки нет устойчивого checkpoint подготовки SSH"
	case "vpn.cleanup", "hysteria2.uninstall":
		if step == "hysteria.uninstall.cleanup" {
			return ""
		}
	case "shoes.update", "shoes.addresses.update", "hysteria2.update", "amneziawg.update", "masque.update", "hysteria2.addresses.update", "amneziawg.addresses.update":
		if step != SettingsRollback && containsStep(SettingsSteps, step) {
			return ""
		}
		return "Настройки используют предметный откат; исправьте их на странице настроек после завершения отката"
	case "cascade.update":
		if step != CascadeRollback && containsStep(CascadeSteps, step) {
			return ""
		}
		return "Каскад использует предметный откат; завершите восстановление перед новой настройкой"
	case "release.vps", "release.lazgate":
		if step == ReleaseAdmission || step == ReleaseNotStarted || step == ReleaseFirewall || step == ReleaseLaunch || step == ReleaseObserve || step == ReleaseConfirm || step == ReleaseAck || step == ReleaseResume {
			return ""
		}
		return "Неизвестный этап обновления"
	}
	return "Для этого типа операции нет адаптера безопасного продолжения"
}

func PrepareContinuation(kind string, m queue.Message, attempt util.UUID, now time.Time) (queue.Message, error) {
	if reason := ContinuationReason(kind, m.Type); reason != "" {
		return m, errors.New(reason)
	}
	if strings.HasPrefix(m.Type, ReinstallPrefix) {
		var p Reinstallation
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return m, err
		}
		inner, err := PrepareContinuation(p.Kind, p.Inner, attempt, now)
		if err != nil {
			return m, err
		}
		p.Inner = inner
		p.RetryID = attempt
		m = p.Message(ReinstallPrefix + inner.Type)
		return m, nil
	}
	m.ID = util.New()
	m.Status = queue.StatusPending
	m.AvailableAt = now
	m.ExpirationBase = now
	m.Deadline = time.Time{}
	m.Error = ""
	m.ResultPayload = nil
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(m.Payload, &envelope); err != nil || envelope == nil {
		return m, errors.New("Некорректный checkpoint операции")
	}
	envelope["retry_id"], _ = json.Marshal(attempt)
	switch m.Type {
	case SettingsFirewall, SettingsApply, SettingsTunnelApply, SettingsTunnelVerify, SettingsRoutingFirewall, SettingsRoutingApply, SettingsRoutingVerify:
		var p SettingsUpdate
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return m, err
		}
		if p.PreviousRecovery.IsZero() {
			p.PreviousRecovery = p.RecoveryID()
		}
		delete(envelope, "firewall_prepared")
		envelope["previous_recovery"], _ = json.Marshal(p.PreviousRecovery)
		envelope["recovery_attempt"], _ = json.Marshal(attempt)
		m.Type = SettingsApply
	}
	// Keep the accepted snapshot: resumption is not a new global inspection.
	if IsInstallPreparation(m.Type) {
		var state InstallSystemState
		if err := json.Unmarshal(m.Payload, &state); err != nil {
			return m, err
		}
		envelope["retry"], _ = json.Marshal(true)
	}
	if m.Type == "shoes.install.certificate" || m.Type == "shoes.install.wait_agent" {
		wait := 15 * time.Minute
		if m.Type == "shoes.install.wait_agent" {
			wait = 90 * time.Second
		}
		envelope["deadline_ms"], _ = json.Marshal(now.Add(wait).UnixMilli())
	}
	if strings.HasPrefix(m.Type, "awg.install.") && !strings.HasSuffix(m.Type, ".bootstrap") {
		var state map[string]json.RawMessage
		if err := json.Unmarshal(envelope["state"], &state); err != nil || state == nil {
			return m, errors.New("Некорректный checkpoint AmneziaWG")
		}
		state["runs"], _ = json.Marshal(0)
		state["deadline"], _ = json.Marshal(now.Add(AWGOperationLifetime))
		envelope["state"], _ = json.Marshal(state)
		if m.Type == "awg.install.poll" {
			m.Type = "awg.install.launch"
		}
	}
	if containsStep(SettingsSteps, m.Type) || containsStep(CascadeSteps, m.Type) || containsStep(CascadeReinstallSteps, m.Type) {
		envelope["deadline_ms"], _ = json.Marshal(now.Add(SettingsStepLifetime).UnixMilli())
		envelope["dns_deadline_ms"], _ = json.Marshal(now.Add(2 * time.Hour).UnixMilli())
	}
	if strings.HasPrefix(kind, "release.") && m.Type != FinishOperationMarker {
		var p ReleaseUpdate
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return m, err
		}
		if p.ExecutorVersion != 2 {
			return m, errors.New("Старый исполнитель не сохранял место остановки; требуется очистка или ручное восстановление")
		}
		p.StartedAt = now
		p.ConfirmAttempts = 0
		p.ConfirmError = ""
		p.LaunchError = ""
		p.ConfirmationStartedAt = time.Time{}
		if m.Type == ReleaseAdmission || m.Type == ReleaseNotStarted {
			m.Type = ReleaseAdmission
			// No executor has been launched. Revalidate the original reviewed plan.
			p.RetryID = util.UUID{}
		} else if m.Type != ReleaseAck && m.Type != ReleaseFirewall {
			p.RetryID = attempt
			m.Type = ReleaseResume
		}
		m.Payload, _ = json.Marshal(p)
		return m, nil
	}
	m.Payload, _ = json.Marshal(envelope)
	return m, nil
}

func resumableInstallStep(prefix, step string) bool {
	if !strings.HasPrefix(step, prefix) {
		return false
	}
	steps := map[string]string{
		"shoes.install.":    "bootstrap addresses dns binary dns_wait ufw_rules config register agent start wait_agent certificate verify linux",
		"hysteria.install.": "bootstrap addresses dns install_or_detect dns_wait ufw_certificate certificate ufw_rules write_config register_node install_agent start_service verify wait_agent done",
		"awg.install.":      "bootstrap addresses dns prepare launch poll ufw_rules handoff register agent verify wait_agent apply_settings dns_wait done",
		"masque.install.":   "bootstrap addresses dns binary dns_wait ufw_certificate certificate ufw_rules config register agent start verify wait_agent",
	}
	for _, suffix := range strings.Fields(steps[prefix]) {
		if step == prefix+suffix {
			return true
		}
	}
	return false
}

func containsStep(steps []string, step string) bool {
	for _, candidate := range steps {
		if candidate == step {
			return true
		}
	}
	return false
}
