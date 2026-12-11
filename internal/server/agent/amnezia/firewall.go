package amnezia

import (
	"context"
	"fmt"
	"laz/internal/common/hostfirewall"
	awgconfig "laz/internal/common/protocol/amnezia/config"
	"laz/internal/server/common/model"
	"net/netip"
	"strings"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
)

func prepareAWGUFW(ctx context.Context, run, fresh provisioning.RunCommand, host string, installation util.UUID, port int, networks []netip.Prefix) error {
	policy, err := provisioning.ObserveUFWForApply(ctx, run)
	if err != nil || policy.Mode == firewall.UFWAbsent {
		return err
	}
	if err := provisioning.EnsureUFWListener(ctx, run, fresh, uninstall.Amnezia, host, installation, firewall.UDP, port); err != nil {
		return err
	}
	return ensureAWGTransitUFW(ctx, run, fresh, installation, networks)
}

func ensureAWGTransitUFW(ctx context.Context, run, fresh provisioning.RunCommand, installation util.UUID, networks []netip.Prefix) error {
	routes, err := awgRoutes(ctx, run, networks)
	if err != nil {
		return err
	}
	for _, flow := range routes {
		if err := provisioning.EnsureUFWRoute(ctx, run, fresh, uninstall.Amnezia, installation, flow); err != nil {
			return err
		}
	}
	return nil
}

func (i *Installer) prepareInstallUFW(ctx context.Context, s AWGState, run provisioning.RunCommand) error {
	if i.awgExecute != nil {
		// The injected executor replaces the physical SSH installation.
		return nil
	}
	policy, err := provisioning.ObserveUFWForApply(ctx, run)
	if err != nil || policy.Mode != firewall.UFWActive {
		return err
	}
	network, err := netip.ParsePrefix(s.Input.Subnet)
	if err != nil {
		return err
	}
	fresh := func(ctx context.Context, script string) (string, error) {
		client := i.nativeClient(s)
		defer client.Close()
		return client.FirewallCommand(ctx, script)
	}
	if err := prepareAWGUFW(ctx, run, fresh, s.Input.SSHHost, s.Identity.InstallationID, s.Input.ListenPort, []netip.Prefix{network}); err != nil {
		return err
	}
	path := util.ShellQuote(firewall.AmneziaUFWMarker)
	_, err = run(ctx, "set -eu\n"+uninstall.HostLockScript+fmt.Sprintf("test ! -L %[1]s\nif ! test -e %[1]s; then install -m 644 /dev/null %[1]s; fi\ntest \"$(stat -c '%%u:%%a' %[1]s)\" = 0:644\n", path))
	return err
}

func awgRoutes(ctx context.Context, run provisioning.RunCommand, networks []netip.Prefix) ([]firewall.Flow, error) {
	return hostfirewall.ParticipantVPNTransit(ctx, run, "awg0", networks)
}

func awgNetworks(c model.AmneziaWGNodeConfig) ([]netip.Prefix, error) {
	network, err := netip.ParsePrefix(c.ClientIPv4CIDR)
	if err != nil {
		return nil, err
	}
	networks := []netip.Prefix{network}
	if c.OutgoingIPv6 {
		address, err := awgconfig.TunnelIPv6(c.NodeID, c.ServerIPv4)
		if err != nil {
			return nil, err
		}
		networks = append(networks, netip.PrefixFrom(address, 64).Masked())
	}
	return networks, nil
}

func (s SettingsOperation) applyUFW(ctx context.Context, c model.AmneziaWGNodeConfig, previous *model.AmneziaWGNodeConfig, routeChange bool) error {
	if _, ok := s.Store.(provisioning.NodeSSHStore); !ok {
		return nil
	}
	instance, installation, run, err := provisioning.ActiveFirewallAccess(s.Store, c.NodeID)
	if err != nil {
		return err
	}
	current, err := run(provisioning.ObservationContext(ctx), "if test -f "+firewall.AmneziaUFWMarker+"; then echo managed; fi")
	if err != nil || strings.TrimSpace(current) != "managed" {
		return err
	}
	networks, err := awgNetworks(c)
	if err != nil {
		return err
	}
	port := awgListenPort(c)
	if previous == nil {
		return prepareAWGUFW(ctx, run, run, instance.Host, installation, port, networks)
	}
	if routeChange || previous.ClientIPv4CIDR != c.ClientIPv4CIDR || previous.OutgoingIPv6 != c.OutgoingIPv6 ||
		c.OutgoingIPv6 && previous.ServerIPv4 != c.ServerIPv4 {
		routes, err := awgRoutes(ctx, run, networks)
		if err != nil {
			return err
		}
		script, err := uninstall.UFWRetireRoutesProcedure(uninstall.Amnezia, installation, routes)
		if err != nil {
			return err
		}
		if err := provisioning.RetireUFWRules(ctx, run, "set -eu\n"+script); err != nil {
			return err
		}
	}
	if awgListenPort(*previous) != port {
		obsolete := provisioning.SettingsUFWPortFlows(firewall.UDP, awgListenPort(*previous))
		if err := provisioning.RetireSettingsUFWListeners(ctx, run, uninstall.Amnezia, installation, obsolete); err != nil {
			return err
		}
	}
	if err := provisioning.EnsureSettingsUFWListener(ctx, run, uninstall.Amnezia, instance.Host, installation, firewall.UDP, port); err != nil {
		return err
	}
	return ensureAWGTransitUFW(ctx, run, run, installation, networks)
}

func awgListenPort(c model.AmneziaWGNodeConfig) int {
	if c.ListenPort != 0 {
		return c.ListenPort
	}
	return c.EndpointPort
}

// ReconcileUFWTransit follows changes in the host's default routes for an
// installation which already uses the UFW adapter.
func (s SettingsOperation) ReconcileUFWTransit(ctx context.Context, node util.UUID, apply bool) (bool, error) {
	_, installation, run, err := provisioning.ActiveFirewallAccess(s.Store, node)
	if err != nil {
		return false, err
	}
	state, err := run(provisioning.ObservationContext(ctx), "if test -f "+firewall.AmneziaUFWMarker+" && test ! -L "+firewall.AmneziaUFWMarker+" && test \"$(stat -c '%u:%a' "+firewall.AmneziaUFWMarker+")\" = 0:644; then echo managed; fi")
	if err != nil || strings.TrimSpace(state) != "managed" {
		return false, err
	}
	observe := func() ([]firewall.Flow, error) {
		config, err := s.Store.GetAmneziaWGNodeConfig(node)
		if err != nil {
			return nil, err
		}
		networks, err := awgNetworks(config)
		if err != nil {
			return nil, err
		}
		return awgRoutes(ctx, run, networks)
	}
	if apply {
		return true, provisioning.ReconcileVPNTransit(ctx, run, uninstall.Amnezia, installation, observe)
	}
	routes, err := observe()
	if err != nil {
		return false, err
	}
	return provisioning.VPNTransitChanged(ctx, run, uninstall.Amnezia, installation, routes)
}
