package provisioning

import (
	"context"
	"encoding/json"
	"fmt"
	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
	"slices"
	"strings"
)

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
		scope, err := firewall.UFWRouteScope(route)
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
