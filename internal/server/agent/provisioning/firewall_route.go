package provisioning

import (
	"context"
	"encoding/json"
	"fmt"
	"laz/internal/server/agent/provisioning/uninstall"
	"net/netip"
	"slices"
	"strings"

	"laz/internal/common/firewall"
	cascadeconfig "laz/internal/common/protocol/cascade"
	"laz/internal/common/util"
)

// VPNTransit reads the current main-table default routes without routing a
// probe through a cascade. The tunnel egress is passed explicitly by callers.
func VPNTransit(ctx context.Context, run RunCommand, input string, networks []netip.Prefix, tunnel string) ([]firewall.Flow, error) {
	var flows []firewall.Flow
	for _, network := range networks {
		if !network.IsValid() {
			return nil, fmt.Errorf("invalid VPN network")
		}
		family := firewall.IPv4
		if network.Addr().Is6() {
			family = firewall.IPv6
		}
		raw, err := run(ObservationContext(ctx), fmt.Sprintf("ip -%d -j route show table main default", family))
		if err != nil {
			return nil, err
		}
		var routes []struct {
			Device   string `json:"dev"`
			NextHops []struct {
				Device string `json:"dev"`
			} `json:"nexthops"`
		}
		if err := json.Unmarshal([]byte(raw), &routes); err != nil {
			return nil, err
		}
		seen := map[string]bool{}
		add := func(device string) {
			if device == "" || device == input || device == "lo" || seen[device] {
				return
			}
			seen[device] = true
			flows = append(flows, firewall.Flow{Family: family, Direction: firewall.Routed, Input: input, Output: device, Source: network.Masked()})
		}
		for _, route := range routes {
			if route.Device != "lz-awg-out" {
				add(route.Device)
			}
			for _, hop := range route.NextHops {
				if hop.Device != "lz-awg-out" {
					add(hop.Device)
				}
			}
		}
		if len(seen) == 0 && tunnel == "" {
			return nil, fmt.Errorf("IPv%d для %s: в основной таблице нет маршрута по умолчанию", family, input)
		}
		add(tunnel)
	}
	slices.SortFunc(flows, func(a, b firewall.Flow) int { return strings.Compare(a.String(), b.String()) })
	return flows, nil
}

// ParticipantVPNTransit uses the installed participant configuration to
// decide which IP families may forward to the cascade tunnel.
func ParticipantVPNTransit(ctx context.Context, run RunCommand, iface string, networks []netip.Prefix) ([]firewall.Flow, error) {
	var link, target string
	for _, participant := range cascadeconfig.Participants {
		if participant.Interface == iface {
			link, target = cascadeconfig.Directory+"/"+participant.Link, participant.Target
			break
		}
	}
	if link == "" {
		return nil, fmt.Errorf("unknown cascade participant interface %s", iface)
	}
	qLink, qTarget := util.ShellQuote(link), util.ShellQuote(target)
	raw, err := run(ObservationContext(ctx), "set -eu\nif test -e "+qLink+" || test -L "+qLink+"; then\n"+
		"test -L "+qLink+"\ntest \"$(readlink "+qLink+")\" = "+qTarget+"\n"+
		"test ! -L "+qTarget+"\ntest \"$(stat -c '%u' "+qTarget+")\" = 0\ncat "+qTarget+"\nfi\n")
	if err != nil {
		return nil, err
	}
	var participant cascadeconfig.Participant
	enrolled := strings.TrimSpace(raw) != ""
	if enrolled {
		if err := json.Unmarshal([]byte(raw), &participant); err != nil {
			return nil, err
		}
		if participant.Version != cascadeconfig.SchemaVersion || participant.Source.Interface != iface {
			return nil, fmt.Errorf("cascade participant configuration does not match %s", iface)
		}
	}
	var out []firewall.Flow
	for _, network := range networks {
		var tunnel string
		if enrolled && (network.Addr().Is4() || participant.IPv6) {
			tunnel = "lz-awg-out"
		}
		flows, err := VPNTransit(ctx, run, iface, []netip.Prefix{network}, tunnel)
		if err != nil {
			return nil, err
		}
		out = append(out, flows...)
	}
	slices.SortFunc(out, func(a, b firewall.Flow) int { return strings.Compare(a.String(), b.String()) })
	return out, nil
}

// VPNTransitChanged compares the effective firewall plan with the owned
// records. Equivalent external rules are never adopted or retired.
func VPNTransitChanged(ctx context.Context, run RunCommand, component uninstall.Component, installation util.UUID, routes []firewall.Flow) (bool, error) {
	out, err := run(ObservationContext(ctx), firewall.InspectUFWPolicy)
	if err != nil {
		return false, err
	}
	policy, err := firewall.ParseUFWPolicy(out)
	if err != nil || policy.Mode == firewall.UFWAbsent {
		return false, err
	}
	requirements := make([]firewall.Requirement, 0, len(routes))
	expected := make(map[string]bool, len(routes))
	for _, route := range routes {
		scope, err := uninstall.UFWRouteScope(route)
		if err != nil {
			return false, err
		}
		expected[scope] = true
		requirements = append(requirements, firewall.Requirement{Flow: route, Reason: "VPN transit route change"})
	}
	plan, err := firewall.PlanUFW(policy, requirements)
	if err != nil {
		return false, err
	}
	for _, entry := range plan {
		if entry.Blocked() || entry.NeedsAllow() {
			return true, nil
		}
	}
	script, err := uninstall.ListUFWRouteRecords(component, installation)
	if err != nil {
		return false, err
	}
	procedure, err := uninstall.ProcedureVersion.Path(component)
	if err != nil {
		return false, err
	}
	// The first sweep after a LazGate upgrade may precede delivery of the
	// current lifecycle script. Skip its inventory until the journaled
	// reconciliation has installed the version to the host.
	raw, err := run(ObservationContext(ctx), "if test -x "+util.ShellQuote(procedure)+"; then\n"+script+"else\nprintf '%s\\n' unavailable\nfi\n")
	if err != nil {
		return false, err
	}
	if strings.TrimSpace(raw) == "unavailable" {
		return true, nil
	}
	var records []struct {
		Scope string `json:"scope"`
		Phase string `json:"phase"`
	}
	if err := json.Unmarshal([]byte(raw), &records); err != nil {
		return false, err
	}
	for _, record := range records {
		if !expected[record.Scope] || record.Phase != "confirmed" {
			return true, nil
		}
	}
	return false, nil
}

// ReconcileVPNTransit installs each new route before retiring older owned
// routes. Re-read the routing requirements before removal.
func ReconcileVPNTransit(ctx context.Context, run RunCommand, component uninstall.Component, installation util.UUID, observe func() ([]firewall.Flow, error)) error {
	routes, err := observe()
	if err != nil {
		return err
	}
	if _, err := run(ctx, uninstall.PrepareInstallationScript(component, installation)); err != nil {
		return err
	}
	for _, route := range routes {
		if err := EnsureUFWRoute(ctx, run, run, component, installation, route); err != nil {
			return err
		}
	}
	current, err := observe()
	if err != nil {
		return err
	}
	if !slices.Equal(routes, current) {
		return fmt.Errorf("VPN egress changed while reconciling UFW")
	}
	retire, err := uninstall.UFWReconcileRoutesProcedure(component, installation, routes)
	if err != nil {
		return err
	}
	return RetireUFWRules(ctx, run, retire)
}
