package hysteria

import (
	"context"
	"net"
	"slices"
	"strconv"

	"laz/internal/common/firewall"
	"laz/internal/common/managedweb"
	hy2config "laz/internal/common/protocol/hysteria/config"
	hysteriasettings "laz/internal/server/agent/hysteria/settings"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
)

func changedHysteriaPorts(p operations.SettingsUpdate, rollback bool) (old, next int, err error) {
	if p.PreviousHysteria == nil || p.Hysteria == nil {
		return 0, 0, nil
	}
	previous, err := hysteriasettings.Settings(*p.PreviousHysteria)
	if err != nil {
		return 0, 0, err
	}
	current, err := hysteriasettings.Settings(*p.Hysteria)
	if err != nil {
		return 0, 0, err
	}
	old, next = previous.ListenPort, current.ListenPort
	if rollback {
		old, next = next, old
	}
	return old, next, nil
}

func (s SettingsOperation) prepareFirewall(ctx context.Context, p operations.SettingsUpdate, rollback bool) (bool, error) {
	old, next, err := changedHysteriaPorts(p, rollback)
	if err != nil {
		return false, err
	}
	retiredWeb, addedWeb, err := webListenerChanges(p, rollback)
	if err != nil || old == next && len(addedWeb) == 0 && len(retiredWeb) == 0 {
		return false, err
	}
	instance, installation, run, err := provisioning.ActiveFirewallAccess(s.Store, p.NodeID)
	if err != nil {
		return false, err
	}

	var obsolete []firewall.Flow
	if old != next {
		obsolete = provisioning.SettingsUFWPortFlows(firewall.UDP, old)
	}
	sharedHTTPS := false
	if len(retiredWeb)+len(addedWeb) > 0 {
		shared, err := probeHysteriaSharedWeb(ctx, run)
		if err != nil {
			return false, err
		}
		sharedHTTPS = shared && slices.Contains(addedWeb, "auto")
		retiredWeb, addedWeb = effectiveWebChanges(shared, retiredWeb, addedWeb)
		for _, address := range retiredWeb {
			host, number, err := net.SplitHostPort(address)
			if err != nil {
				return false, err
			}
			port, err := strconv.Atoi(number)
			if err != nil {
				return false, err
			}
			if host == "" {
				obsolete = append(obsolete, provisioning.SettingsUFWPortFlows(firewall.TCP, port)...)
				continue
			}
			flow, needed, err := provisioning.BoundUFWListenerFlow(host, firewall.TCP, port)
			if err != nil {
				return false, err
			}
			if needed {
				obsolete = append(obsolete, flow)
			}
		}
	}

	switched := len(obsolete) != 0
	if err := provisioning.RetireSettingsUFWListeners(ctx, run, uninstall.Hysteria, installation, obsolete); err != nil {
		return switched, err
	}
	if old != next {
		if err := provisioning.EnsureSettingsUFWListener(ctx, run, uninstall.Hysteria, instance.Host, installation, firewall.UDP, next); err != nil {
			return switched, err
		}
	}
	for _, address := range addedWeb {
		host, number, err := net.SplitHostPort(address)
		if err != nil {
			return switched, err
		}
		port, err := strconv.Atoi(number)
		if err != nil {
			return switched, err
		}
		rebind := len(webBindsAtPort(retiredWeb, number)) != 0
		if host != "" && rebind {
			err = provisioning.EnsureHysteriaBoundWebUFW(ctx, run, installation, host, port)
		} else if host != "" {
			err = provisioning.EnsureSettingsBoundUFWListener(ctx, run, uninstall.Hysteria, installation, host, firewall.TCP, port)
		} else if rebind || sharedHTTPS && port == 443 {
			err = provisioning.EnsureHysteriaWildcardWebUFW(ctx, run, run, instance.Host, installation, port, sharedHTTPS && port == 443)
		} else {
			err = provisioning.EnsureSettingsUFWListener(ctx, run, uninstall.Hysteria, instance.Host, installation, firewall.TCP, port)
		}
		if err != nil {
			return switched, err
		}
	}
	return switched, nil
}

func webListenerChanges(p operations.SettingsUpdate, rollback bool) (retired, added []string, err error) {
	if p.PreviousHysteria == nil || p.Hysteria == nil {
		return nil, nil, nil
	}
	before, err := hysteriasettings.Settings(*p.PreviousHysteria)
	if err != nil {
		return nil, nil, err
	}
	after, err := hysteriasettings.Settings(*p.Hysteria)
	if err != nil {
		return nil, nil, err
	}
	if rollback {
		before, after = after, before
	}
	web := func(m hy2config.Masquerade) []string {
		// With automatic web mode the actual public listener is determined
		// after probing shared Caddy, not from the native fallback defaults.
		if m.Type != "off" && m.WebMode == "auto" {
			return []string{"auto"}
		}
		http, https, _ := m.WebListeners()
		var result []string
		for _, address := range []string{http, https} {
			if address != "" && !slices.Contains(result, address) {
				result = append(result, address)
			}
		}
		return result
	}
	old, next := web(before.Masquerade), web(after.Masquerade)
	for _, addr := range old {
		if !slices.Contains(next, addr) {
			retired = append(retired, addr)
		}
	}
	for _, addr := range next {
		if !slices.Contains(old, addr) {
			added = append(added, addr)
		}
	}
	return retired, added, nil
}

func effectiveWebChanges(shared bool, retired, added []string) ([]string, []string) {
	expand := func(values []string) []string {
		var out []string
		for _, value := range values {
			if value == "auto" {
				if !shared {
					out = append(out, ":80")
				}
				out = append(out, ":443")
			} else {
				out = append(out, value)
			}
		}
		return out
	}
	old, next := expand(retired), expand(added)
	return slices.DeleteFunc(slices.Clone(old), func(addr string) bool { return slices.Contains(next, addr) }),
		slices.DeleteFunc(slices.Clone(next), func(addr string) bool { return slices.Contains(old, addr) })
}

func webBindsAtPort(addresses []string, number string) []string {
	var binds []string
	for _, address := range addresses {
		host, port, err := net.SplitHostPort(address)
		if err == nil && port == number {
			binds = append(binds, host)
		}
	}
	return binds
}

func probeHysteriaSharedWeb(ctx context.Context, run provisioning.RunCommand) (bool, error) {
	raw, err := run(provisioning.ObservationContext(ctx), managedweb.ProbeScript)
	if err != nil {
		return false, err
	}
	return managedweb.ParseProbe(raw)
}
