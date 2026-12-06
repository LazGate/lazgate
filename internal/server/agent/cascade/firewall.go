package cascade

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	linuxcascade "laz/internal/cascade"
	"laz/internal/common/domainname"
	"laz/internal/common/firewall"
	awgconfig "laz/internal/common/protocol/amnezia/config"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
)

// checkTunnelEgress checks the exact endpoint before replacing a live tunnel.
// A DNS name is resolved from the source participant's network namespace.
func (s *Service) checkTunnelEgress(ctx context.Context, p operations.CascadeUpdate, endpoint string, port int) error {
	if p.Deferred || p.ExitMaintenance {
		return nil
	}
	ctx = provisioning.ObservationContext(ctx)
	raw, err := s.runOperation(ctx, p, firewall.InspectUFWPolicy)
	if err != nil {
		return fmt.Errorf("обследование UFW на входе каскада: %w", err)
	}
	policy, err := firewall.ParseUFWPolicy(raw)
	if err != nil || policy.Mode != firewall.UFWActive {
		return err
	}
	host, err := domainname.Host(endpoint)
	if err != nil {
		return fmt.Errorf("адрес выхода каскада: %w", err)
	}
	addresses := []string{host}
	if _, err := netip.ParseAddr(host); err != nil {
		result, err := s.runOperation(ctx, p, "LC_ALL=C getent ahosts "+provisioning.ShellQuote(host))
		if err != nil {
			return fmt.Errorf("разрешение адреса выхода каскада %s: %w", host, err)
		}
		addresses = nil
		for _, line := range strings.Split(result, "\n") {
			if fields := strings.Fields(line); len(fields) != 0 {
				addresses = append(addresses, fields[0])
			}
		}
	}
	flows, err := tunnelEgressRequirements(addresses, port)
	if err != nil {
		return err
	}
	plan, err := firewall.PlanUFW(policy, flows)
	if err != nil {
		return err
	}
	for _, entry := range plan {
		if entry.Blocked() {
			return fmt.Errorf("UFW на входе каскада, %s: %s", entry.Flow, entry.Detail)
		}
	}
	return nil
}

func tunnelEgressRequirements(addresses []string, port int) ([]firewall.Requirement, error) {
	if len(addresses) == 0 || port < 1 || port > 65535 {
		return nil, fmt.Errorf("не удалось определить адрес и UDP-порт выхода каскада")
	}
	var out []firewall.Requirement
	for _, value := range addresses {
		addr, err := netip.ParseAddr(value)
		if err != nil {
			return nil, fmt.Errorf("некорректный адрес выхода каскада: %w", err)
		}
		addr = addr.Unmap()
		family := firewall.IPv4
		if addr.Is6() {
			family = firewall.IPv6
		}
		out = append(out, firewall.Requirement{
			Flow: firewall.Flow{
				Family: family, Direction: firewall.Outgoing, Transport: firewall.UDP,
				Port: uint16(port), Destination: netip.PrefixFrom(addr, addr.BitLen()),
			},
			Reason: "исходящий туннель каскада",
		})
	}
	return firewall.Requirements(out)
}

// prepareTunnelTransit adds the narrowly scoped route via the outgoing
// interface before publishing the Linux routing policy.
func (s *Service) prepareTunnelTransit(ctx context.Context, p operations.CascadeUpdate, id util.UUID, source string, outgoingIPv6 bool) error {
	if p.Deferred || p.ExitMaintenance {
		return nil
	}
	raw, err := s.runOperation(provisioning.ObservationContext(ctx), p, firewall.InspectUFWPolicy)
	if err != nil {
		return err
	}
	policy, err := firewall.ParseUFWPolicy(raw)
	if err != nil || policy.Mode == firewall.UFWAbsent {
		return err
	}
	var networks []string
	component, iface := uninstall.Amnezia, "awg0"
	if source == "masque" {
		component, iface = uninstall.Masque, "masque0"
		cfg, err := s.Store.GetMasqueNodeConfig(id)
		if err != nil {
			return err
		}
		config, err := masqueconfig.Decode([]byte(cfg.SettingsJSON))
		if err != nil || !config.IP.Enabled {
			return err
		}
		networks = append(networks, config.IP.IPv4Pool)
		if cfg.OutgoingIPv6 && outgoingIPv6 {
			networks = append(networks, config.IP.IPv6Pool)
		}
	} else {
		cfg, err := s.Store.GetAmneziaWGNodeConfig(id)
		if err != nil {
			return err
		}
		networks = append(networks, cfg.ClientIPv4CIDR)
		if cfg.OutgoingIPv6 && outgoingIPv6 {
			address, err := awgconfig.TunnelIPv6(id, cfg.ServerIPv4)
			if err != nil {
				return err
			}
			networks = append(networks, netip.PrefixFrom(address, 64).Masked().String())
		}
	}
	_, installation, fresh, err := provisioning.ActiveFirewallAccess(s.Store, id)
	if err != nil {
		return err
	}
	if !p.SettingsRecovery.IsZero() {
		phase, err := provisioning.RunVPNSettingsRecovery(ctx, s.Store, component, id, p.SettingsRecovery, "begin-rules")
		if err != nil {
			return err
		}
		if phase != "pending" {
			return operations.ErrSettingsRecoveryExpired
		}
		ctx = provisioning.SettingsRecoveryContext(ctx, p.SettingsRecovery)
	}
	for _, value := range networks {
		prefix, err := netip.ParsePrefix(value)
		if err != nil {
			return err
		}
		family := firewall.IPv4
		if prefix.Addr().Is6() {
			family = firewall.IPv6
		}
		flow := firewall.Flow{Family: family, Direction: firewall.Routed, Input: iface, Output: linuxcascade.OutgoingInterface, Source: prefix.Masked()}
		if err := provisioning.EnsureUFWRoute(ctx, fresh, fresh, component, installation, flow); err != nil {
			return err
		}
	}
	return nil
}
