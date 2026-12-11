package masque

import (
	"context"
	"fmt"
	"laz/internal/common/hostfirewall"
	"net/netip"
	"slices"
	"strings"

	"laz/internal/common/firewall"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
)

func (i *Installer) prepareUFWListeners(ctx context.Context, state installState, run runner) error {
	policy, err := provisioning.ObserveUFWForApply(ctx, provisioning.RunCommand(run))
	if err != nil || policy.Mode != firewall.UFWActive {
		return err
	}
	if err := provisioning.CheckUFWOutboundRequirements(ctx, provisioning.RunCommand(run), masqueProxyRequirements(state.Input.Settings, state.OutgoingIPv6)); err != nil {
		return err
	}
	for _, listener := range state.Input.Settings.Listeners {
		if err := provisioning.EnsureUFWListener(ctx, provisioning.RunCommand(run), i.freshFirewallSSH(state), uninstall.Masque,
			state.Input.SSHHost, state.InstallationID, masqueTransport(listener), listener.Port); err != nil {
			return err
		}
	}
	if err := ensureMasqueTransit(ctx, provisioning.RunCommand(run), i.freshFirewallSSH(state), state.InstallationID, state.Input.Settings, state.OutgoingIPv6); err != nil {
		return err
	}
	// The native agent reads this installation choice whenever it regenerates
	// the network script. Do not write the marker before the rules are ready.
	marker := util.ShellQuote(masqueconfig.UFWListenerMarker)
	_, err = run(ctx, "set -eu\n"+uninstall.HostLockScript+"install -d -m 750 /etc/masque\n"+
		"test ! -L "+marker+"\n"+
		"if ! test -e "+marker+"; then install -m 600 /dev/null "+marker+"; fi\n")
	return err
}

func ensureMasqueTransit(ctx context.Context, run, fresh provisioning.RunCommand, installation util.UUID, config masqueconfig.Config, ipv6 bool) error {
	flows, err := masqueRoutes(ctx, run, config, ipv6)
	if err != nil {
		return err
	}
	for _, flow := range flows {
		if err := provisioning.EnsureUFWRoute(ctx, run, fresh, uninstall.Masque, installation, flow); err != nil {
			return err
		}
	}
	return nil
}

func masqueRoutes(ctx context.Context, run provisioning.RunCommand, config masqueconfig.Config, ipv6 bool) ([]firewall.Flow, error) {
	if !config.IP.Enabled {
		return nil, nil
	}
	networks := []netip.Prefix{netip.MustParsePrefix(config.IP.IPv4Pool)}
	if ipv6 {
		networks = append(networks, netip.MustParsePrefix(config.IP.IPv6Pool))
	}
	return hostfirewall.ParticipantVPNTransit(ctx, run, "masque0", networks)
}

func masqueProxyRequirements(config masqueconfig.Config, ipv6 bool) []firewall.Requirement {
	var transports []firewall.Transport
	if config.TCP.Enabled {
		transports = append(transports, firewall.TCP)
	}
	if config.UDP.Enabled {
		transports = append(transports, firewall.UDP)
	}
	return firewall.ProxyEgressRequirements(transports, ipv6)
}

func masqueTransport(listener masqueconfig.Listener) firewall.Transport {
	if listener.Transport == masqueconfig.HTTP2 {
		return firewall.TCP
	}
	return firewall.UDP
}

// masqueListenerChanges calculates the difference from the actual settings
// carried by the existing queue message. The same operation restores the old
// permissions when the agent switches back.
func masqueListenerChanges(p operations.SettingsUpdate, rollback bool) (retired, added []masqueconfig.Listener, connectIP bool, err error) {
	if p.PreviousMasque == nil || p.Masque == nil {
		return nil, nil, false, nil
	}
	before, err := masqueconfig.Decode([]byte(p.PreviousMasque.SettingsJSON))
	if err != nil {
		return nil, nil, false, err
	}
	after, err := masqueconfig.Decode([]byte(p.Masque.SettingsJSON))
	if err != nil {
		return nil, nil, false, err
	}
	if rollback {
		before, after = after, before
	}
	for _, l := range before.Listeners {
		if !slices.Contains(after.Listeners, l) {
			retired = append(retired, l)
		}
	}
	for _, l := range after.Listeners {
		if !slices.Contains(before.Listeners, l) {
			added = append(added, l)
		}
	}
	return retired, added, after.IP != before.IP || p.Masque.OutgoingIPv6 != p.PreviousMasque.OutgoingIPv6, nil
}

func managedMasqueUFW(ctx context.Context, run provisioning.RunCommand) (bool, error) {
	marker := util.ShellQuote(masqueconfig.UFWListenerMarker)
	out, err := run(provisioning.ObservationContext(ctx), "set -eu\n"+
		"if test -e "+marker+" || test -L "+marker+"; then\n"+
		" test ! -L "+marker+"\n test \"$(stat -c '%u:%a' "+marker+")\" = 0:600\n echo managed\nelse\n echo native\nfi\n")
	if err != nil {
		return false, err
	}
	switch strings.TrimSpace(out) {
	case "managed":
		return true, nil
	case "native":
		return false, nil
	default:
		return false, fmt.Errorf("не удалось определить происхождение правил MASQUE")
	}
}

func (s SettingsOperation) prepareFirewall(ctx context.Context, p operations.SettingsUpdate, rollback bool) (bool, error) {
	retired, added, connectIP, err := masqueListenerChanges(p, rollback)
	if err != nil || p.Masque == nil || p.PreviousMasque == nil {
		return false, err
	}
	previous, target := p.PreviousMasque, p.Masque
	if rollback {
		previous, target = target, previous
	}
	before, err := masqueconfig.Decode([]byte(previous.SettingsJSON))
	if err != nil {
		return false, err
	}
	config, err := masqueconfig.Decode([]byte(target.SettingsJSON))
	if err != nil {
		return false, err
	}
	proxyChanged := before.TCP.Enabled != config.TCP.Enabled || before.UDP.Enabled != config.UDP.Enabled ||
		previous.OutgoingIPv6 != target.OutgoingIPv6
	if len(retired) == 0 && len(added) == 0 && !connectIP && !proxyChanged {
		return false, nil
	}
	instance, installation, run, err := provisioning.ActiveFirewallAccess(s.Store, p.NodeID)
	if err != nil {
		return false, err
	}
	if proxyChanged {
		if err := provisioning.CheckUFWOutboundRequirements(ctx, run, masqueProxyRequirements(config, target.OutgoingIPv6)); err != nil {
			return false, err
		}
	}
	managed, err := managedMasqueUFW(ctx, run)
	if err != nil || !managed {
		return false, err
	}
	if connectIP {
		routes, err := masqueRoutes(ctx, run, config, target.OutgoingIPv6)
		if err != nil {
			return false, err
		}
		script, err := uninstall.UFWRetireRoutesProcedure(uninstall.Masque, installation, routes)
		if err != nil {
			return false, err
		}
		if err := provisioning.RetireUFWRules(ctx, run, "set -eu\n"+uninstall.PrepareInstallationScript(uninstall.Masque, installation)+script); err != nil {
			return false, err
		}
		if err := ensureMasqueTransit(ctx, run, run, installation, config, target.OutgoingIPv6); err != nil {
			return false, err
		}
	}
	switched := len(retired) != 0
	if switched {
		var obsolete []firewall.Flow
		for _, listener := range retired {
			obsolete = append(obsolete, provisioning.SettingsUFWPortFlows(masqueTransport(listener), listener.Port)...)
		}
		if err := provisioning.RetireSettingsUFWListeners(ctx, run, uninstall.Masque, installation, obsolete); err != nil {
			return true, err
		}
	}
	for _, l := range added {
		if !rollback && !switched {
			options := "-H -lun"
			if masqueTransport(l) == firewall.TCP {
				options = "-H -ltn"
			}
			sockets, err := run(provisioning.ObservationContext(ctx), fmt.Sprintf("ss %s 'sport = :%d'", options, l.Port))
			if err != nil {
				return false, err
			}
			if strings.TrimSpace(sockets) != "" {
				return false, fmt.Errorf("порт MASQUE %s/%d уже занят; настройки VPN сохранены", masqueTransport(l), l.Port)
			}
		}
		if err := provisioning.EnsureSettingsUFWListener(ctx, run, uninstall.Masque, instance.Host, installation, masqueTransport(l), l.Port); err != nil {
			return switched, err
		}
	}
	return switched, nil
}

func (i *Installer) freshFirewallSSH(state installState) provisioning.RunCommand {

	return func(ctx context.Context, script string) (string, error) {
		var output string
		err := i.withSSH(ctx, state, func(run runner) error {
			var err error
			output, err = run(ctx, script)
			return err
		})
		return output, err
	}
}

// ReconcileUFWTransit follows changes to direct egress and retains the
// cascade egress of CONNECT-IP when the installation is still enrolled.
func (s SettingsOperation) ReconcileUFWTransit(ctx context.Context, node util.UUID, apply bool) (bool, error) {
	_, installation, run, err := provisioning.ActiveFirewallAccess(s.Store, node)
	if err != nil {
		return false, err
	}
	managed, err := managedMasqueUFW(ctx, run)
	if err != nil || !managed {
		return false, err
	}
	observe := func() ([]firewall.Flow, error) {
		current, err := s.Store.GetMasqueNodeConfig(node)
		if err != nil {
			return nil, err
		}
		config, err := masqueconfig.Decode([]byte(current.SettingsJSON))
		if err != nil {
			return nil, err
		}
		return masqueRoutes(ctx, run, config, current.OutgoingIPv6)
	}
	if apply {
		return true, provisioning.ReconcileVPNTransit(ctx, run, uninstall.Masque, installation, observe)
	}
	routes, err := observe()
	if err != nil {
		return false, err
	}
	return provisioning.VPNTransitChanged(ctx, run, uninstall.Masque, installation, routes)
}
