package provisioning

import (
	"context"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
)

// ReadFirewallSSHConnection runs as the authenticated management account so
// sudo cannot strip the SSH_CONNECTION value supplied by sshd.
const ReadFirewallSSHConnection = "printf '%s\\n' \"${SSH_CONNECTION:?missing SSH connection metadata}\"\n"

func firewallSSHFlow(ctx context.Context, fresh RunCommand) (firewall.Flow, error) {
	out, err := fresh(ObservationContext(ctx), ReadFirewallSSHConnection)
	if err != nil {
		return firewall.Flow{}, fmt.Errorf("не удалось подтвердить исходный управляющий SSH-доступ: %w", err)
	}
	fields := strings.Fields(out)
	if len(fields) != 4 {
		return firewall.Flow{}, fmt.Errorf("sshd не вернул адреса и порты управляющего подключения")
	}
	source, sourceErr := netip.ParseAddr(fields[0])
	destination, destinationErr := netip.ParseAddr(fields[2])
	sourcePort, sourcePortErr := strconv.ParseUint(fields[1], 10, 16)
	port, portErr := strconv.ParseUint(fields[3], 10, 16)
	if sourceErr != nil || destinationErr != nil || sourcePortErr != nil || portErr != nil || sourcePort == 0 || port == 0 {
		return firewall.Flow{}, fmt.Errorf("некорректные адреса или порты управляющего SSH-подключения")
	}
	source = source.Unmap().WithZone("")
	destination = destination.Unmap().WithZone("")
	if source.Is6() != destination.Is6() {
		return firewall.Flow{}, fmt.Errorf("семейства адресов управляющего SSH-подключения не совпадают")
	}
	family := firewall.IPv4
	if destination.Is6() {
		family = firewall.IPv6
	}
	return firewall.Flow{
		Family: family, Direction: firewall.Incoming, Transport: firewall.TCP, Port: uint16(port),
		Source: netip.PrefixFrom(source, source.BitLen()), Destination: netip.PrefixFrom(destination, destination.BitLen()),
	}, nil
}

func overlapsManagementSSH(flow, ssh firewall.Flow) bool {
	return flow.Family == ssh.Family && flow.Direction == firewall.Incoming &&
		flow.Transport == firewall.TCP && flow.Port == ssh.Port &&
		(!flow.Source.IsValid() || flow.Source.Overlaps(ssh.Source)) &&
		(!flow.Destination.IsValid() || flow.Destination.Overlaps(ssh.Destination))
}

// RetireUFWRules checks the trusted SSH path before and after the host
// removes obsolete resources. The host procedure checks resource ownership
// and actual consumers before changing a rule.
func RetireUFWRules(ctx context.Context, run RunCommand, script string) error {
	if _, err := firewallSSHFlow(ctx, run); err != nil {
		return err
	}
	if _, err := run(ctx, script); err != nil {
		return err
	}
	if _, err := firewallSSHFlow(ctx, run); err != nil {
		return fmt.Errorf("после очистки UFW не удалось открыть новое управляющее SSH-подключение: %w", err)
	}
	return nil
}

// SettingsUFWPortFlows includes both families so an obsolete saved rule is
// retired even when the host no longer has a public address in that family.
func SettingsUFWPortFlows(transport firewall.Transport, port int) []firewall.Flow {
	return []firewall.Flow{
		{Family: firewall.IPv4, Direction: firewall.Incoming, Transport: transport, Port: uint16(port)},
		{Family: firewall.IPv6, Direction: firewall.Incoming, Transport: transport, Port: uint16(port)},
	}
}

func RetireSettingsUFWListeners(ctx context.Context, run RunCommand, component uninstall.Component, installation util.UUID, obsolete []firewall.Flow) error {
	if len(obsolete) == 0 {
		return nil
	}
	policy, err := ObserveUFWForApply(ctx, run)
	if err != nil || policy.Mode == firewall.UFWAbsent {
		return err
	}
	ssh, err := firewallSSHFlow(ctx, run)
	if err != nil {
		return err
	}
	prepare := "set -eu\n" + uninstall.PrepareInstallationScript(component, installation)
	var changes strings.Builder
	for _, flow := range obsolete {
		if overlapsManagementSSH(flow, ssh) {
			inspect, err := uninstall.UFWFlowProcedure(component, installation, flow, "inspect", [32]byte{}, util.UUID{})
			if err != nil {
				return err
			}
			raw, err := run(ctx, prepare+inspect)
			if err != nil {
				return err
			}
			lines := strings.Split(strings.TrimSpace(raw), "\n")
			if lines[len(lines)-1] == "LAZGATE_UFW_RECORD absent" {
				continue
			}
			return fmt.Errorf("правило %s пересекает действующий управляющий SSH: %s", flow, ssh)
		}
		line, err := uninstall.UFWFlowProcedure(component, installation, flow, "retire-switch", [32]byte{}, util.UUID{})
		if err != nil {
			return err
		}
		changes.WriteString(line)
	}
	if changes.Len() == 0 {
		return nil
	}
	if _, err := run(ctx, prepare+changes.String()); err != nil {
		return err
	}
	if _, err := firewallSSHFlow(ctx, run); err != nil {
		return fmt.Errorf("после смены разрешений UFW не удалось открыть управляющий SSH: %w", err)
	}
	return nil
}
