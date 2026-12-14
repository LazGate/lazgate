package installer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"

	"laz/internal/common/firewall"
	"laz/internal/common/hostfirewall"
	masqueconfig "laz/internal/common/protocol/masque/config"
)

// PanelUFWPlan reviews existing VPN consumers and the planned panel on the same host.
func PanelUFWPlan(connection string, out io.Writer) error {
	return panelFirewall(connection, out, firewall.UFWInactive, false)
}

func ActivePanelPlan(out io.Writer) error {
	return panelFirewall("", out, firewall.UFWActive, false)
}

func VerifyPanelUFW(connection string) error {
	return panelFirewall(connection, io.Discard, firewall.UFWActive, false)
}

func VerifyPanelVPNPaths(connection string) error {
	return panelFirewall(connection, os.Stdout, firewall.UFWActive, true)
}
func panelFirewall(connection string, out io.Writer, expected firewall.UFWMode, verifyTraffic bool) error {
	var req []firewall.Requirement
	inspect := func(script string) (string, error) {
		data, err := exec.Command("/bin/sh", "-c", script).CombinedOutput()
		if err != nil {
			return "", fmt.Errorf("UFW inspection: %w: %.256s", err, data)
		}
		return string(data), nil
	}
	raw, err := inspect(firewall.InspectUFWPolicy)
	if err != nil {
		return err
	}
	p, err := firewall.ParseUFWPolicy(raw)
	if err != nil {
		return err
	}
	if p.Mode == firewall.UFWAbsent && expected == firewall.UFWInactive {
		p, err = hostfirewall.InspectNewPackagePolicy(context.Background(), func(_ context.Context, s string) (string, error) { return inspect(s) })
		if err != nil {
			return err
		}
	} else if p.Mode != expected {
		return fmt.Errorf("expected %s UFW, observed %s", expected, p.Mode)
	} else if _, err = inspect(firewall.CheckStockUFWHooks); err != nil {
		return err
	}

	if connection != "" || expected != firewall.UFWActive {
		ssh, err := hostfirewall.SSHActivationRequirements(context.Background(), runLocalNetwork, connection, p.GlobalIPv6)
		if err != nil {
			return err
		}
		req = append(req, ssh...)
	}
	nameservers, err := inspect(firewall.InspectNameservers)
	if err != nil {
		return err
	}
	dns, resolverErr := firewall.ResolverRequirements(nameservers)
	req = append(req, dns...)
	for _, f := range []firewall.Family{firewall.IPv4, firewall.IPv6} {
		if f == firewall.IPv6 && !p.GlobalIPv6 {
			continue
		}
		// CA and release download hosts can change address or redirect. Check
		// existing HTTPS egress without granting an unbounded permission.
		req = append(req, firewall.Requirement{Flow: firewall.Flow{Family: f, Direction: firewall.Outgoing, Transport: firewall.TCP, Port: 443}, Reason: "ACME and HTTPS downloads"})
		if resolverErr != nil {
			// A local forwarding resolver can hide its upstream endpoints.
			// Verify that existing policy permits DNS for this family.
			for _, proto := range []firewall.Transport{firewall.UDP, firewall.TCP} {
				req = append(req, firewall.Requirement{Flow: firewall.Flow{Family: f, Direction: firewall.Outgoing, Transport: proto, Port: 53}, Reason: "DNS upstream"})
			}
		}
		req = append(req, firewall.ManagedCaddyListeners(f)...)
	}
	run := runLocalNetwork
	ctx := context.Background()
	grpc, err := hostfirewall.PanelListeners(ctx, run, p.GlobalIPv6, true)
	if err != nil {
		return err
	}
	req = append(req, grpc...)
	if expected == firewall.UFWActive && connection == "" {
		entries, err := firewall.PlanUFW(p, req)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Blocked() || entry.NeedsAllow() {
				return fmt.Errorf("%s: %s", entry.Flow, entry.Detail)
			}
		}
		return json.NewEncoder(out).Encode(ufwPlan{Entries: entries, Policies: p.ConfiguredDefaults})
	}
	installed, endpoints, problems := hostfirewall.InstalledVPNRequirements(ctx, run, p.GlobalIPv6, p.GlobalIPv6)
	if len(problems) > 0 {
		return errors.Join(problems...)
	}
	req = append(req, installed...)
	if len(endpoints) > 0 {
		outbound, problems := hostfirewall.ObserveActivationEgress(ctx, run, false, endpoints, nil, p.GlobalIPv6)
		if len(problems) > 0 {
			return errors.Join(problems...)
		}
		req = append(req, outbound...)
	}
	if err := hostfirewall.CheckActivationSockets(ctx, run, req, p.GlobalIPv6); err != nil {
		return err
	}
	entries, err := firewall.PlanActivation(p, req)
	if err != nil {
		return err
	}
	changes := []ufwRuleChange{}
	for _, entry := range entries {
		if entry.Blocked() {
			return fmt.Errorf("%s: %s", entry.Flow, entry.Detail)
		}
		if expected == firewall.UFWActive && entry.Direction != firewall.Outgoing && !entry.IsAllowPresent() {
			return fmt.Errorf("UFW permission missing after activation: %s", entry.Flow)
		}
		if entry.NeedsAllow() {
			args, err := entry.AllowArguments()
			if err != nil {
				return err
			}
			change := ufwRuleChange{Family: entry.Family, Args: args}
			if entry.Component != "" {
				owner := &panelRuleOwner{Component: entry.Component, Port: entry.Port}
				if entry.Direction == firewall.Routed {
					owner.Port = 1
					owner.Transport, err = firewall.UFWRouteScope(entry.Flow)
				} else {
					owner.Transport, err = firewall.UFWListenerScope(entry.Flow)
				}
				if err != nil {
					return err
				}
				change.Owner = owner
			}
			changes = append(changes, change)
		}
	}
	if verifyTraffic {
		err := hostfirewall.VerifyInstalledTraffic(ctx, run, installed)
		if idle, ok := err.(*hostfirewall.UnobservedTraffic); ok && ctx.Err() == nil {
			_, err = fmt.Fprintln(out, idle.Paths)
		}
		return err
	}
	return json.NewEncoder(out).Encode(ufwPlan{changes, entries, p.ConfiguredDefaults})
}

type panelRuleOwner struct {
	Component    string `json:"component"`
	Transport    string `json:"transport"`
	Port         uint16 `json:"port"`
	Installation string `json:"installation,omitempty"`
}
type ufwRuleChange struct {
	Owner  *panelRuleOwner `json:"owner,omitempty"`
	Family firewall.Family `json:"family"`
	Args   []string        `json:"args"`
}

type ufwPlan struct {
	Changes  []ufwRuleChange               `json:"changes"`
	Entries  []firewall.PlanEntry          `json:"entries"`
	Policies map[firewall.Direction]string `json:"policies"`
}

func runLocalNetwork(ctx context.Context, script string) (string, error) {
	data, err := exec.CommandContext(ctx, "/bin/sh", "-c", script).Output()
	if err != nil {
		return "", fmt.Errorf("host network inspection failed: %w", err)
	}
	return strings.TrimSpace(string(data)), nil
}

// RemainingPanelConsumers reads configured consumers that can outlive the panel,
// including the HTTP listeners of a stopped Hysteria service.
func RemainingPanelConsumers(out io.Writer, shared bool) error {
	ctx := context.Background()
	var sockets []firewall.Requirement
	for _, port := range []uint16{80, 443, 9443} {
		flows, _, err := hostfirewall.PublicTCPListeners(ctx, runLocalNetwork, port, true)
		if err != nil {
			return err
		}
		sockets = append(sockets, flows...)
	}
	if !shared {
		return json.NewEncoder(out).Encode(sockets)
	}
	flows, err := hostfirewall.InstalledHysteriaFlows(ctx, runLocalNetwork, true, true)
	if err != nil {
		return err
	}
	endpoints, err := hostfirewall.InstalledAgentEndpoints(ctx, runLocalNetwork)
	if err != nil {
		return err
	}
	for _, endpoint := range endpoints {
		req, err := hostfirewall.AgentEndpointRequirements(endpoint, true)
		if err != nil {
			return err
		}
		flows = append(flows, req...)
	}
	raw, err := hostfirewall.ReadInstalledNetworkConfig(ctx, runLocalNetwork, "masque", "masque.toml", "root")
	if err != nil {
		return err
	}
	if raw != "" {
		req, _, err := masqueconfig.InstalledFirewallRequirements([]byte(raw))
		if err != nil {
			return fmt.Errorf("cannot inspect remaining MASQUE permissions")
		}
		flows = append(flows, req...)
	}
	raw, err = runLocalNetwork(ctx, firewall.InspectNameservers)
	if err != nil {
		return err
	}
	dns, err := firewall.ResolverRequirements(raw)
	if err != nil {
		// A forwarding resolver can conceal its upstream. Preserve only DNS.
		for _, f := range []firewall.Family{firewall.IPv4, firewall.IPv6} {
			for _, proto := range []firewall.Transport{firewall.TCP, firewall.UDP} {
				dns = append(dns, firewall.Requirement{Flow: firewall.Flow{Family: f, Direction: firewall.Outgoing, Transport: proto, Port: 53}, Reason: "DNS upstream"})
			}
		}
	}
	flows = append(flows, dns...)
	return json.NewEncoder(out).Encode(append(flows, sockets...))
}

func PanelGRPCFamilies(out io.Writer) error {
	ctx := context.Background()
	global, err := runLocalNetwork(ctx, firewall.InspectPublicIPv6)
	if err != nil {
		return err
	}
	flows, err := hostfirewall.PanelListeners(ctx, runLocalNetwork, global == "GLOBAL6: yes", false)
	if err != nil {
		return err
	}
	if len(flows) == 0 {
		return fmt.Errorf("no public agent gRPC listener on port 9443")
	}
	var families []int
	for _, flow := range flows {
		family := int(flow.Family)
		if !slices.Contains(families, family) {
			families = append(families, family)
		}
	}
	slices.Sort(families)
	return json.NewEncoder(out).Encode(families)
}
