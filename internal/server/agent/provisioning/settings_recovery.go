package provisioning

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"laz/internal/common/diagnostics"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
)

type settingsRecoveryKey struct{}
type settingsGroupKey struct{}

func SettingsRecoveryContext(ctx context.Context, operation util.UUID) context.Context {
	return context.WithValue(ctx, settingsRecoveryKey{}, operation)
}

func SettingsGroupContext(ctx context.Context, group util.UUID) context.Context {
	return context.WithValue(ctx, settingsGroupKey{}, group)
}

func SettingsGroupPrefix(ctx context.Context) string {
	group, _ := ctx.Value(settingsGroupKey{}).(util.UUID)
	if group.IsZero() {
		return ""
	}
	return "export LAZGATE_SETTINGS_GROUP=" + group.String() + "\n"
}

func ParseSettingsRecoveryPhase(raw string) (string, error) {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	phase, ok := strings.CutPrefix(lines[len(lines)-1], "LAZGATE_SETTINGS ")
	if !ok {
		return "", errors.New("не удалось подтвердить состояние восстановления настроек")
	}
	return phase, nil
}

func RunVPNSettingsRecovery(ctx context.Context, source any, component uninstall.Component, node, operation util.UUID, action string) (string, error) {
	if _, ok := source.(NodeSSHStore); !ok {
		return "absent", nil
	}
	_, installation, run, err := ActiveFirewallAccess(source, node)
	if err != nil {
		return "", err
	}
	path, err := uninstall.ProcedureVersion.Path(component)
	if err != nil {
		return "", err
	}
	script := "set -eu\n" + SettingsGroupPrefix(ctx)
	switch action {
	case "begin", "begin-group", "begin-rules", "rollback", "abort":
		script += uninstall.PrepareInstallationScript(component, installation)
	case "check", "vote", "commit", "forget":
	default:
		return "", fmt.Errorf("unknown VPN settings recovery action %q", action)
	}
	script += "/bin/sh " + util.ShellQuote(path) + " settings-" + action + " " + installation.String() + " " + operation.String() + "\n"
	raw, err := run(ctx, script)
	if err != nil {
		return "", err
	}
	return ParseSettingsRecoveryPhase(raw)
}

// ApplyRecoverableVPNSettings keeps an independent recovery deadline on the VPN
// host until the verified apply is acknowledged over a new SSH connection.
func ApplyRecoverableVPNSettings(ctx context.Context, source any, component uninstall.Component, node, operation util.UUID, rollback, deferCommit bool, apply func(context.Context) (string, error)) (string, error) {
	if operation.IsZero() {
		return apply(ctx)
	}
	if _, ok := source.(NodeSSHStore); !ok {
		return apply(ctx)
	}
	// A Shoes domain change may wait up to 15 minutes for ACME. Leave time
	// for the agent response and final SSH checks before host recovery at 20m.
	timeout := 6 * time.Minute
	if component == uninstall.Shoes {
		timeout = 18 * time.Minute
	}
	ctx, stop := context.WithTimeout(ctx, timeout)
	defer stop()
	invoke := func(ctx context.Context, action string, id util.UUID) (string, error) {
		return RunVPNSettingsRecovery(ctx, source, component, node, id, action)
	}
	if rollback {
		action := "rollback"
		if deferCommit {
			action = "abort"
		}
		phase, err := invoke(ctx, action, operation)
		if err != nil {
			return "", err
		}
		switch phase {
		case "rolled-back":
			return "", nil
		case "committed", "absent":
			if SettingsGroupPrefix(ctx) != "" {
				if phase == "absent" {
					return "", nil
				}
				return "", errors.New("группа настроек уже подтверждена")
			}
			operation = operation.Derive("rollback")
			ctx = SettingsGroupContext(ctx, util.UUID{})
		default:
			return "", fmt.Errorf("не удалось восстановить настройки %s: %s", component, phase)
		}
	}
	action := "begin"
	if deferCommit && !rollback {
		action = "begin-group"
	}
	phase, err := invoke(ctx, action, operation)
	if err != nil {
		return "", err
	}
	switch phase {
	case "committed":
		return "", nil
	case "rolling-back", "rolled-back", "expired":
		return "Истёк срок подтверждения настроек VPN. Запущено локальное восстановление.", nil
	case "pending":
	default:
		return "", fmt.Errorf("не удалось подготовить восстановление настроек %s: %s", component, phase)
	}
	reason, applyErr := apply(SettingsRecoveryContext(ctx, operation))
	if SettingsGroupPrefix(ctx) != "" && (applyErr != nil || reason != "") {
		if reason == "" {
			reason = "Не удалось применить настройки VPN; требуется отмена группы"
			slog.Error("VPN settings group apply failed", "operation_id", operation, "error", diagnostics.Text(applyErr.Error()))
		}
		return reason, nil
	}
	if applyErr == nil && reason == "" {
		if deferCommit && !rollback {
			return "", nil
		}
		var commitErr error
		phase, commitErr = invoke(ctx, "commit", operation)
		if commitErr == nil && phase == "committed" {
			return "", nil
		}
		applyErr = fmt.Errorf("не подтверждено сохранение настроек %s (%s)", component, phase)
		if commitErr != nil {
			applyErr = errors.Join(applyErr, commitErr)
		}
	}
	recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 45*time.Second)
	defer cancel()
	phase, err = invoke(recovery, "rollback", operation)
	if err == nil && phase == "committed" && reason == "" {
		// The host committed before the SSH response was lost.
		return "", nil
	}
	if err != nil {
		return reason, errors.Join(applyErr, fmt.Errorf("локальное восстановление %s продолжится на узле: %w", component, err))
	}
	if phase != "rolled-back" {
		return reason, errors.Join(applyErr, fmt.Errorf("не подтверждено локальное восстановление %s: %s", component, phase))
	}
	if reason == "" {
		slog.Error("VPN settings restored on the host", "operation_id", operation, "component", component, "error", diagnostics.Text(applyErr.Error()))
		reason = "Не удалось применить настройки VPN. Предыдущее состояние восстановлено на узле."
	}
	return reason, nil
}
