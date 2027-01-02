package provisioning

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
	"laz/internal/server/common/model"
)

func EnsureUFWListener(ctx context.Context, run, fresh RunCommand, component uninstall.Component, host string, installation util.UUID, transport firewall.Transport, port int) error {
	return ensureWildcardUFWListener(ctx, run, fresh, component, host, installation, transport, port, "")
}

func EnsureSettingsUFWListener(ctx context.Context, run RunCommand, component uninstall.Component, host string, installation util.UUID, transport firewall.Transport, port int) error {
	return ensureWildcardUFWListener(ctx, run, run, component, host, installation, transport, port, "settings")
}

// EnsureShoesCaddyUFW runs before publishing the new site's Caddy fragment.
// The host still checks the unit, PID and executable of any existing listener.
func EnsureShoesCaddyUFW(ctx context.Context, run, fresh RunCommand, host string, installation util.UUID, port int) error {
	return ensureWildcardUFWListener(ctx, run, fresh, uninstall.Shoes, host, installation, firewall.TCP, port, "shared-caddy")
}

func EnsureHysteriaWildcardWebUFW(ctx context.Context, run, fresh RunCommand, host string, installation util.UUID, port int, shared bool) error {
	scope := "rebind"
	if shared {
		scope = "shared-https"
	}
	return ensureWildcardUFWListener(ctx, run, fresh, uninstall.Hysteria, host, installation, firewall.TCP, port, scope)
}

func ensureWildcardUFWListener(ctx context.Context, run, fresh RunCommand, component uninstall.Component, host string, installation util.UUID, transport firewall.Transport, port int, webScope string) error {
	if port < 1 || port > 65535 {
		return fmt.Errorf("invalid VPN listener port")
	}
	policy, err := ObserveUFWForApply(ctx, run)
	if err != nil || !policy.HasRuleTables() {
		return err
	}

	if _, err := run(ObservationContext(ctx), firewall.CheckStockUFWHooks); err != nil {
		return fmt.Errorf("проверка hooks UFW перед подготовкой listener: %w", err)
	}

	families := []firewall.Family{firewall.IPv4}
	address, _ := netip.ParseAddr(host)
	if policy.GlobalIPv6 || address.Is6() && !address.Is4In6() {
		families = append(families, firewall.IPv6)
	}
	requirements := make([]firewall.Requirement, 0, len(families))
	for _, family := range families {
		req := firewall.Requirement{
			Flow:   firewall.Flow{Family: family, Direction: firewall.Incoming, Transport: transport, Port: uint16(port)},
			Reason: string(component) + " listener",
		}
		requirements = append(requirements, req)
	}
	return ensureUFWRules(ctx, run, fresh, component, installation, policy, requirements, webScope)
}

// EnsureUFWRoute prepares one explicitly scoped VPN transit rule. Callers
// enumerate the currently used direct and tunnel egress interfaces.
func EnsureUFWRoute(ctx context.Context, run, fresh RunCommand, component uninstall.Component, installation util.UUID, flow firewall.Flow) error {
	policy, err := ObserveUFWForApply(ctx, run)
	if err != nil || !policy.HasRuleTables() {
		return err
	}
	if _, err := run(ObservationContext(ctx), firewall.CheckStockUFWHooks); err != nil {
		return err
	}
	return ensureUFWRules(ctx, run, fresh, component, installation, policy,
		[]firewall.Requirement{{Flow: flow, Reason: string(component) + " VPN transit"}}, "")
}

func ensureUFWRules(ctx context.Context, run, fresh RunCommand, component uninstall.Component, installation util.UUID, policy firewall.UFWPolicy, requirements []firewall.Requirement, webScope string) error {
	plan, observed, err := ufwExecutionPlan(ctx, policy, requirements)
	if err != nil {
		return err
	}
	for _, entry := range plan {
		if entry.Blocked() && !entry.NeedsRecovery() {
			return fmt.Errorf("UFW для %s: %s", entry.Flow, entry.Detail)
		}
	}
	if _, err := run(ctx, uninstall.PrepareInstallationScript(component, installation)); err != nil {
		return err
	}
	for i, entry := range plan {
		current := observed[i]
		family := entry.Flow.Family
		digest, ok := policy.RuleFileDigest(family)
		if !ok {
			return fmt.Errorf("UFW: неизвестен отпечаток правил IPv%d", family)
		}
		call := func(action string, marker util.UUID) (string, error) {
			if action == "open" {
				if webScope == "settings" {
					return uninstall.OpenSettingsUFWListener(component, installation, entry.Flow, digest, policy.Mode)
				}
				if webScope != "" {
					return uninstall.OpenWebUFW(component, installation, entry.Flow, digest, policy.Mode, webScope)
				}
				return uninstall.OpenPlannedUFWRule(component, installation, entry.Flow, digest, policy.Mode)
			}
			return uninstall.UFWFlowProcedure(component, installation, entry.Flow, action, digest, marker)
		}
		inspect, err := call("inspect", util.UUID{})
		if err != nil {
			return err
		}
		raw, err := run(ctx, inspect)
		if err != nil {
			return err
		}
		switch strings.TrimSpace(raw) {
		case "LAZGATE_UFW_RECORD absent":
			if current.NeedsRecovery() || entry.NeedsAllow() && !current.NeedsAllow() {
				return fmt.Errorf("UFW для %s: %s; отсутствует сохранённое намерение панели для восстановления", entry.Flow, current.Detail)
			}
			if !entry.NeedsAllow() {
				if policy.Mode == firewall.UFWActive {
					if err := RecordFirewallResult(ctx, "UFW permission already in effect", entry); err != nil {
						return err
					}
				}
				continue
			}
		case "LAZGATE_UFW_RECORD present":
		default:
			return fmt.Errorf("UFW: не удалось проверить происхождение правила IPv%d", family)
		}

		ssh, err := firewallSSHFlow(ctx, fresh)
		if err != nil {
			return err
		}
		if overlapsManagementSSH(entry.Flow, ssh) {
			return fmt.Errorf("разрешение %s пересекает действующий управляющий SSH: %s", entry.Flow, ssh)
		}
		open, err := call("open", util.UUID{})
		if err != nil {
			return err
		}
		receipt, err := run(ctx, open)
		if err != nil {
			return err
		}
		lines := strings.Split(strings.TrimSpace(receipt), "\n")
		value, ok := strings.CutPrefix(lines[len(lines)-1], "LAZGATE_UFW_APPLIED ")
		marker, err := util.Parse(value)
		if !ok || err != nil {
			return fmt.Errorf("не удалось прочитать подтверждение изменения UFW")
		}
		confirm, err := call("confirm", marker)
		if err != nil {
			return err
		}
		if _, err := fresh(ctx, confirm); err != nil {
			return fmt.Errorf("новое SSH-подключение для подтверждения UFW не завершилось: %w", err)
		}
		if policy.Mode == firewall.UFWActive {
			name := "UFW permission confirmed"
			if entry.NeedsAllow() {
				name = "Installation UFW permission confirmed"
			}
			if err := RecordFirewallResult(ctx, name, entry); err != nil {
				return err
			}
		}
	}
	return nil
}

func ActiveFirewallAccess(source any, node util.UUID) (model.NodeInstance, util.UUID, RunCommand, error) {
	store, ok := source.(interface {
		NodeSSHStore
		GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error)
	})
	if !ok {
		return model.NodeInstance{}, util.UUID{}, nil, fmt.Errorf("управляющий SSH для обновления правил VPN недоступен")
	}
	instance, err := store.GetActiveNodeInstance(node)
	if err != nil {
		return model.NodeInstance{}, util.UUID{}, nil, err
	}
	installation, err := store.GetActiveAgentInstallation(instance.ID)
	if err != nil {
		return model.NodeInstance{}, util.UUID{}, nil, err
	}
	run := func(ctx context.Context, script string) (string, error) {
		access, err := CurrentInstallationAccess(source, node, instance.ID, installation.ID,
			SSHConfig{Trust: store, Host: instance.Host, Port: instance.SSHPort, User: instance.SSHUser, PrivateKey: instance.SSHKey})
		if err != nil {
			return "", err
		}
		conn, err := DialSSH(ctx, access)
		if err != nil {
			return "", err
		}
		defer conn.Close()
		if operation, ok := ctx.Value(settingsRecoveryKey{}).(util.UUID); ok && ctx.Value(observationOnlyKey{}) != true &&
			script != ReadFirewallSSHConnection {
			script = "export LAZGATE_SETTINGS_OPERATION=" + operation.String() + "\n" + script
		}
		return RunPrivilegedSSH(ctx, conn, script)
	}
	return instance, installation.ID, run, nil
}

// BoundUFWListenerFlow turns an explicit binding into one address-family
// requirement. Loopback services never receive a public rule.
func BoundUFWListenerFlow(bind string, transport firewall.Transport, port int) (firewall.Flow, bool, error) {
	addr, err := netip.ParseAddr(bind)
	if err != nil || addr.Zone() != "" || port < 1 || port > 65535 {
		return firewall.Flow{}, false, fmt.Errorf("UFW: не удалось определить точную привязку %q порта %d", bind, port)
	}
	addr = addr.Unmap()
	if addr.IsLoopback() {
		return firewall.Flow{}, false, nil
	}
	family := firewall.IPv4
	if addr.Is6() {
		family = firewall.IPv6
	}
	var destination netip.Prefix
	if !addr.IsUnspecified() {
		destination = netip.PrefixFrom(addr, addr.BitLen())
	}
	return firewall.Flow{Family: family, Direction: firewall.Incoming, Transport: transport, Port: uint16(port), Destination: destination}, true, nil
}

func EnsureBoundUFWListener(ctx context.Context, run, fresh RunCommand, component uninstall.Component, installation util.UUID, bind string, transport firewall.Transport, port int) error {
	return ensureBoundUFWListener(ctx, run, fresh, component, installation, bind, transport, port, "")
}

func EnsureHysteriaBoundWebUFW(ctx context.Context, run RunCommand, installation util.UUID, bind string, port int) error {
	return ensureBoundUFWListener(ctx, run, run, uninstall.Hysteria, installation, bind, firewall.TCP, port, "rebind")
}

func EnsureSettingsBoundUFWListener(ctx context.Context, run RunCommand, component uninstall.Component, installation util.UUID, bind string, transport firewall.Transport, port int) error {
	return ensureBoundUFWListener(ctx, run, run, component, installation, bind, transport, port, "settings")
}

func ensureBoundUFWListener(ctx context.Context, run, fresh RunCommand, component uninstall.Component, installation util.UUID, bind string, transport firewall.Transport, port int, scope string) error {
	flow, needed, err := BoundUFWListenerFlow(bind, transport, port)
	if err != nil || !needed {
		return err
	}
	policy, err := ObserveUFWForApply(ctx, run)
	if err != nil || !policy.HasRuleTables() {
		return err
	}
	if _, err := run(ObservationContext(ctx), firewall.CheckStockUFWHooks); err != nil {
		return err
	}
	return ensureUFWRules(ctx, run, fresh, component, installation, policy,
		[]firewall.Requirement{{Flow: flow, Reason: "explicit listener binding"}}, scope)
}
