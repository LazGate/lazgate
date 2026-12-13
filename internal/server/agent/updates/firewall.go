package updates

import (
	"context"
	"fmt"
	"laz/internal/common/hostfirewall"
	"slices"
	"strconv"
	"strings"
	"time"

	"laz/internal/common/diagnostics"
	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
)

// FirewallReview belongs to the reviewed physical host. It is omitted for
// ordinary updates so older operations retain their original semantics.
type FirewallOwner struct {
	Installation util.UUID `json:"installation"`
	Component    string    `json:"component"`
	Transport    string    `json:"transport"`
	Port         uint16    `json:"port"`
}

type FirewallChange struct {
	Owner  *FirewallOwner  `json:"owner,omitempty"`
	Family firewall.Family `json:"family"`
	Args   []string        `json:"args"`
}
type FirewallReview struct {
	Changes          []FirewallChange              `json:"changes,omitempty"`
	RecoveryBaseline string                        `json:"recovery_baseline,omitempty"`
	Policies         map[firewall.Direction]string `json:"policies,omitempty"`
	Fingerprint      string                        `json:"fingerprint,omitempty"`
	Entries          []firewall.PlanEntry          `json:"entries,omitempty"`
	Blockers         []string                      `json:"blockers,omitempty"`
}

// ReviewFirewall re-observes the selected host at review and admission. Only
// values computed by the server can become part of the durable release plan.
func (s *Service) ReviewFirewall(ctx context.Context, node util.UUID, plan *Plan, enable bool) error {
	names := updatedVPNComponents(*plan)
	if plan.Inventory.UFWMode == firewall.UFWActive && !node.IsZero() && len(names) > 0 {
		run := func(ctx context.Context, script string) (string, error) { return s.Run(ctx, node, script) }
		v6, err := run(provisioning.ObservationContext(ctx), firewall.InspectPublicIPv6)
		if err != nil {
			return err
		}
		global := strings.TrimSpace(v6) == "GLOBAL6: yes"
		plan.NetworkPaths = nil
		for _, name := range names {
			var flows []firewall.Requirement
			switch name {
			case "amnezia":
				flows, err = hostfirewall.InstalledAWGFirewall(ctx, run, global)
			case "masque":
				flows, err = hostfirewall.InstalledMasqueFirewall(ctx, run)
			case "hysteria":
				flows, err = hostfirewall.InstalledHysteriaFlows(ctx, run, global, global)
			}
			if err != nil {
				return err
			}
			for _, flow := range flows {
				if flow.Direction == firewall.Incoming || flow.Direction == firewall.Routed || flow.Reason == "Installed Hysteria 2 cascade exit" {
					flow.Component = name
					plan.NetworkPaths = append(plan.NetworkPaths, firewall.PlanEntry{Requirement: flow})
				}
			}
		}
	}
	if !enable {
		return nil
	}
	review := new(FirewallReview)
	plan.Firewall = review
	switch plan.Inventory.UFWMode {
	case firewall.UFWActive:
		return nil
	case firewall.UFWAbsent:
		review.Policies = firewall.NewPackagePolicy(false).ConfiguredDefaults
	case firewall.UFWInactive:
	default:
		return fmt.Errorf("cannot determine UFW state for this update")
	}
	if node.IsZero() {
		review.Blockers = append(review.Blockers, "An external SSH connection is required to verify the panel update.")
		return nil
	}
	run := func(ctx context.Context, script string) (string, error) { return s.Run(ctx, node, script) }
	raw, err := run(provisioning.ObservationContext(ctx), firewall.InspectUFWPolicy)
	if err != nil {
		return err
	}
	policy, err := firewall.ParseUFWPolicy(raw)
	if err != nil {
		return err
	}
	if policy.Mode != plan.Inventory.UFWMode {
		return fmt.Errorf("UFW state changed during update review")
	}
	absent := policy.Mode == firewall.UFWAbsent
	if absent {
		policy, err = hostfirewall.InspectNewPackagePolicy(ctx, run)
		if err != nil {
			review.Blockers = append(review.Blockers, diagnostics.Text(err.Error()))
			return nil
		}
	}
	review.Policies = policy.ConfiguredDefaults
	if !absent {
		review.Fingerprint = fmt.Sprintf("%x", policy.Fingerprint)
	}
	base, err := s.Source.URL(plan.Release.Version)
	if err != nil {
		return err
	}
	flows, issues := provisioning.HostActivationRequirements(ctx, run, policy.GlobalIPv6, policy.GlobalIPv6, true, nil, []string{base})
	if err := hostfirewall.CheckActivationSockets(ctx, run, flows, policy.GlobalIPv6); err != nil {
		issues = append(issues, err)
	}
	if !absent {
		if _, err := run(provisioning.ObservationContext(ctx), firewall.CheckStockUFWHooks); err != nil {
			issues = append(issues, err)
		}
		review.RecoveryBaseline, err = provisioning.InspectActivationRecovery(ctx, run)
		if err != nil {
			issues = append(issues, err)
		}
	}
	for _, issue := range issues {
		review.Blockers = append(review.Blockers, diagnostics.Text(issue.Error()))
	}
	review.Entries, err = firewall.PlanActivation(policy, flows)
	if err != nil {
		return err
	}
	return planFirewallChanges(review, plan.Inventory.Components)
}

func planFirewallChanges(review *FirewallReview, installed []Installed) error {
	for _, entry := range review.Entries {
		args, err := entry.AllowArguments()
		if err != nil {
			return err
		}
		if len(args) != 0 {
			change := FirewallChange{Family: entry.Family, Args: args}
			if entry.Component != "" {
				owner, err := ruleOwner(installed, entry.Requirement)
				if err != nil {
					review.Blockers = append(review.Blockers, err.Error())
				} else {
					change.Owner = owner
				}
			}
			review.Changes = append(review.Changes, change)
		}
		if entry.Blocked() {
			review.Blockers = append(review.Blockers, entry.Flow.String()+": "+entry.Detail)
		}
	}
	return nil
}

type FirewallRestoredError struct{ Cause error }

func (e *FirewallRestoredError) Error() string { return e.Cause.Error() + "; UFW changes rolled back" }
func (e *FirewallRestoredError) Unwrap() error { return e.Cause }

func ruleOwner(installed []Installed, req firewall.Requirement) (*FirewallOwner, error) {
	var identity util.UUID
	for _, c := range installed {
		if string(c.Component) == req.Component+"-agent" {
			if !identity.IsZero() {
				return nil, fmt.Errorf("ambiguous %s firewall ownership", req.Component)
			}
			identity = c.InstallationID
		}
	}
	if identity.IsZero() {
		return nil, fmt.Errorf("missing installation identity for %s firewall rule", req.Component)
	}
	owner := &FirewallOwner{Component: req.Component, Installation: identity, Port: req.Port}
	var err error
	if req.Direction == firewall.Routed {
		owner.Port = 1
		owner.Transport, err = firewall.UFWRouteScope(req.Flow)
	} else {
		owner.Transport, err = firewall.UFWListenerScope(req.Flow)
	}
	return owner, err
}

func confirmHostFirewall(ctx context.Context, node util.UUID, p Plan, run provisioning.RunCommand, control func(context.Context, string) (string, error), verifyPaths func(context.Context) error) error {
	review := p.Firewall
	if review == nil || p.Inventory.UFWMode == firewall.UFWActive {
		return nil
	}
	if len(review.Blockers) != 0 {
		return fmt.Errorf("%s", review.Blockers[0])
	}
	if node.IsZero() || verifyPaths == nil || (p.Inventory.UFWMode != firewall.UFWAbsent && review.RecoveryBaseline == "") {
		return fmt.Errorf("incomplete UFW confirmation plan")
	}
	phase, err := control(provisioning.WithActionName(ctx, "Prepare UFW rules and rollback"), "ufw-stage")
	if err != nil || phase == "confirmed" {
		return err
	}
	if strings.HasPrefix(phase, "staging_failed:") {
		return &FirewallRestoredError{Cause: stageFailure(phase)}
	}
	if phase == "rolled_back" {
		return &FirewallRestoredError{Cause: fmt.Errorf("previous verification was not confirmed")}
	}
	rollback := func(cause error) error {
		// A dropped SSH path can return only after the VPS watchdog restores UFW.
		recovery, cancel := context.WithTimeout(context.WithoutCancel(ctx), 145*time.Second)
		defer cancel()
		for {
			phase, err := control(recovery, "ufw-rollback")
			if err == nil {
				switch phase {
				case "rolled_back":
					return &FirewallRestoredError{Cause: cause}
				case "confirmed":
					return nil // commit succeeded, but its SSH acknowledgement was lost
				default:
					return fmt.Errorf("%w; unexpected rollback phase %s", cause, phase)
				}
			}
			select {
			case <-recovery.Done():
				return fmt.Errorf("%w; unable to verify the VPS rollback: %v", cause, err)
			case <-time.After(3 * time.Second):
			}
		}
	}
	var requirements []firewall.Requirement
	for _, entry := range review.Entries {
		requirements = append(requirements, entry.Requirement)
	}
	verifyRules := func(expected firewall.UFWMode) error {
		raw, err := run(provisioning.ObservationContext(ctx), firewall.InspectUFWPolicy)
		if err != nil {
			return err
		}
		policy, err := firewall.ParseUFWPolicy(raw)
		if err != nil {
			return err
		}
		if policy.Mode != expected {
			return fmt.Errorf("unexpected UFW mode %s", policy.Mode)
		}
		entries, err := firewall.PlanUFW(policy, requirements)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if entry.Blocked() || entry.NeedsAllow() {
				return fmt.Errorf("%s: %s", entry.Flow, entry.Detail)
			}
		}
		return nil
	}
	if phase == "staged" {
		if err := verifyRules(firewall.UFWInactive); err != nil {
			return rollback(err)
		}
		phase, err = control(provisioning.WithActionName(ctx, "Enable UFW on the server"), "ufw-enable")
		if err != nil {
			return rollback(err)
		}
	}
	if phase != "waiting" {
		return rollback(fmt.Errorf("unexpected UFW receipt phase %q", phase))
	}
	tuple, err := run(provisioning.ObservationContext(ctx), provisioning.ReadFirewallSSHConnection)
	if err != nil {
		return rollback(err)
	}
	ssh, err := firewall.ManagementSSHFlow(tuple)
	if err != nil {
		return rollback(err)
	}
	if !slices.ContainsFunc(requirements, func(req firewall.Requirement) bool {
		return req.Reason == "Management SSH" && req.Family == ssh.Family && req.Direction == ssh.Direction && req.Transport == ssh.Transport && req.Port == ssh.Port && (!req.Source.IsValid() || req.Source.Contains(ssh.Source.Addr())) && (!req.Destination.IsValid() || req.Destination.Contains(ssh.Destination.Addr()))
	}) {
		return rollback(fmt.Errorf("fresh SSH connection used a different management path"))
	}
	if err := verifyRules(firewall.UFWActive); err != nil {
		return rollback(err)
	}
	if err := verifyPaths(ctx); err != nil {
		return rollback(err)
	}
	if err := verifyRules(firewall.UFWActive); err != nil {
		return rollback(err)
	}
	if err := hostfirewall.VerifyRunningTransit(ctx, run, requirements); err != nil {
		return rollback(err)
	}
	if err := hostfirewall.VerifyExistingProxyTraffic(ctx, run, requirements); err != nil {
		return rollback(err)
	}
	phase, err = control(provisioning.WithActionName(ctx, "Commit verified UFW rules"), "ufw-commit")
	if err != nil {
		return rollback(err)
	}
	if phase != "confirmed" {
		return fmt.Errorf("UFW confirmation was not recorded")
	}
	return nil
}

func stageFailure(receipt string) error {
	parts := strings.Split(receipt, ":")
	if len(parts) != 4 {
		return fmt.Errorf("UFW preparation failed")
	}
	actions := map[string]string{
		"listeners":     "inspect listeners",
		"watchdog":      "arm recovery timer",
		"kernel":        "inspect kernel filters",
		"vpn_boot":      "prepare VPN boot hooks",
		"layout":        "prepare persistent rule files",
		"rule":          "append reviewed permission",
		"configuration": "validate staged configuration",
		"sysctl":        "inspect network settings",
	}
	problems := map[string]string{
		"vpn_marker":     "invalid installed VPN firewall marker",
		"ownership":      "uncertain rule ownership",
		"rewrite":        "would overwrite existing rules",
		"changed":        "rules changed during preparation",
		"drift":          "saved and live rules differ",
		"foreign_filter": "conflicting kernel filter",
	}
	label := actions[parts[1]]
	if label == "" {
		label = "prepare firewall configuration"
	}
	if problem := problems[parts[3]]; problem != "" {
		label += ": " + problem
	}
	if status, err := strconv.Atoi(parts[2]); err == nil {
		label += fmt.Sprintf(" (exit %d)", status)
	}
	return fmt.Errorf("UFW preparation failed: %s", label)
}
