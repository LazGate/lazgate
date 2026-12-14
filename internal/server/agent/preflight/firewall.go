package preflight

import (
	"context"
	"errors"
	"fmt"
	"laz/internal/common/hostfirewall"
	"laz/internal/common/util"
	"net/netip"
	"strings"

	"laz/internal/common/firewall"
	"laz/internal/server/agent/provisioning"
)

type FirewallListener = firewall.Listener

type FirewallRequirements struct {
	Endpoints       []hostfirewall.FirewallEndpoint
	DownloadURLs    []string
	Listeners       []FirewallListener
	SharedListeners []FirewallListener
	Flows           []firewall.Requirement
	IPv6Flows       []firewall.Requirement
	ProxyTransports []firewall.Transport
}

func (r FirewallRequirements) flows(globalIPv6, outgoingIPv6 bool) ([]firewall.Requirement, error) {
	out := append([]firewall.Requirement(nil), r.Flows...)
	listeners, err := firewall.ListenerRequirements(r.Listeners, globalIPv6)
	if err != nil {
		return nil, err
	}
	out = append(out, listeners...)
	if outgoingIPv6 {
		out = append(out, r.IPv6Flows...)
	}
	out = append(out, firewall.ProxyEgressRequirements(r.ProxyTransports, outgoingIPv6)...)

	return out, nil
}

func checkUFW(ctx context.Context, r *Report, p Installation, outgoingIPv6 bool, run provisioning.RunCommand, observe func(string, string, any, error)) {
	add := func(c Check, e error) { r.Add(c, e, p.SSH.Password) }
	script := firewall.InspectActiveUFWPolicy
	if p.EnableUFW {
		script = firewall.InspectUFWPolicy
	}
	out, e := run(provisioning.ObservationContext(ctx), script)
	var policy firewall.UFWPolicy
	if e == nil {
		policy, e = firewall.ParseUFWPolicy(out)
	}
	observed := policy
	newPackage := e == nil && p.EnableUFW && policy.Mode == firewall.UFWAbsent
	if newPackage {
		policy, e = hostfirewall.InspectNewPackagePolicy(ctx, run)
	}
	observe(provisioning.UFWPolicyFactID, "SSH UFW CLI configuration and active iptables", provisioning.UFWPolicyFact{
		EnableUFW: p.EnableUFW, ConfiguredDefaults: policy.ConfiguredDefaults, Mode: observed.Mode, Fingerprint: fmt.Sprintf("%x", observed.Fingerprint), IPv6: policy.IPv6, GlobalIPv6: policy.GlobalIPv6,
	}, e)
	check := Check{ID: "ufw-policy", Title: "Состояние и правила UFW", Values: map[string]string{"mode": string(observed.Mode)}}
	switch observed.Mode {
	case firewall.UFWAbsent:
		check.Detail = "UFW отсутствует. Для текущей установки разрешения UFW не требуются."
	case firewall.UFWInactive:
		check.Detail = "UFW выключен. Для текущей установки разрешения UFW не требуются."
	case firewall.UFWActive:
		check.Detail = "UFW активен. Проверены правила UFW CLI и их наличие в активной таблице фильтрации."
	}
	activation := p.EnableUFW && policy.Mode == firewall.UFWInactive
	if newPackage {
		check.Detail = "UFW will be installed inactive with INPUT DROP, OUTPUT ACCEPT and FORWARD DROP. The installer will check these policies before activation."
	} else if activation {
		check.Detail = fmt.Sprintf("UFW activation requested. INPUT %s, OUTPUT %s, FORWARD %s", policy.ConfiguredDefaults[firewall.Incoming], policy.ConfiguredDefaults[firewall.Outgoing], policy.ConfiguredDefaults[firewall.Routed])
	}
	add(check, e)
	if e == nil && policy.Mode != firewall.UFWActive && !activation {
		observe(provisioning.UFWPlanFactID, "Panel firewall planner", []firewall.PlanEntry{}, nil)
	}
	if e == nil && (policy.Mode == firewall.UFWActive || activation) {
		if !newPackage {
			check := Check{ID: "ufw-hooks", Title: "Совместимость системных hooks UFW"}
			_, hooksErr := run(provisioning.ObservationContext(ctx), firewall.CheckStockUFWHooks)
			if hooksErr != nil && r.PackagePlan != nil && strings.HasSuffix(strings.TrimSpace(hooksErr.Error()), firewall.MissingNFTMessage) {
				before := len(r.PackagePlan.Missing)
				if err := r.PackagePlan.AddDependencies(ctx, run, provisioning.NFTDependency()); err != nil {
					hooksErr = err
				} else if len(r.PackagePlan.Missing) > before {
					check.Status = "planned"
					check.Detail = "Install nftables and verify UFW hooks before changing firewall rules."
					r.Checks = append(r.Checks, Check{ID: "package:nftables", Title: "nftables", Status: "planned", Detail: "Will be installed"}, check)
				}
			}
			if check.Status != "planned" {
				add(check, hooksErr)
			}
		}
		sshIP, _ := netip.ParseAddr(p.SSH.Host)
		flows, err := p.Firewall.flows(policy.GlobalIPv6 || sshIP.Is6() && !sshIP.Is4In6(), outgoingIPv6)
		if err == nil {
			requirements := make([]firewall.Requirement, 0, len(flows))
			for _, req := range flows {
				if req.Direction != firewall.Routed || req.Output != "" {
					requirements = append(requirements, req)
					continue
				}
				routes, routeErr := hostfirewall.VPNTransit(ctx, run, req.Input, []netip.Prefix{req.Source}, "")
				if routeErr != nil {
					err = fmt.Errorf("%s: %w", req.Flow, routeErr)
					break
				}
				for _, route := range routes {
					requirements = append(requirements, firewall.Requirement{Flow: route, Reason: req.Reason})
				}
			}
			flows = requirements
		}
		var egress []firewall.Requirement
		var problems []error
		if activation {
			if !newPackage {
				baseline, recoveryErr := provisioning.InspectActivationRecovery(ctx, run)
				observe(provisioning.UFWRecoveryFactID, "SSH UFW recovery baseline", baseline, recoveryErr)
				if recoveryErr != nil {
					add(Check{ID: "ufw-recovery", Title: "UFW recovery"}, recoveryErr)
				}
			}
			egress, problems = provisioning.HostActivationRequirements(ctx, run, policy.GlobalIPv6 || sshIP.Is6() && !sshIP.Is4In6(), policy.GlobalIPv6 || outgoingIPv6, p.Certificate, p.Firewall.Endpoints, p.Firewall.DownloadURLs)
		} else {
			egress, problems = hostfirewall.ObserveInstallationEgress(ctx, run, p.Certificate, p.Firewall.Endpoints, p.Firewall.DownloadURLs)
		}
		if activation {
			hostPlan, hostErr := firewall.PlanActivation(policy, egress)
			observe(provisioning.UFWHostPlanFactID, "Installed host requirements and management access", hostPlan, hostErr)
			if hostErr != nil {
				add(Check{ID: "ufw-host-plan", Title: "UFW activation"}, hostErr)
			}
		}
		flows = append(flows, egress...)
		if activation {
			if socketErr := hostfirewall.CheckActivationSockets(ctx, run, egress, policy.GlobalIPv6); socketErr != nil {
				add(Check{ID: "ufw-sockets", Title: "Public VPS listeners"}, socketErr)
			}
		}
		for index, problem := range problems {
			check := Check{ID: fmt.Sprintf("ufw-egress:%d", index), Title: "Требования VPN к UFW", Detail: problem.Error(), Status: "deferred"}
			if activation || policy.RestrictedOutput() {
				add(check, problem)
			} else {
				r.Checks = append(r.Checks, check)
			}
		}
		var plan []firewall.PlanEntry
		if err == nil {
			if activation {
				plan, err = firewall.PlanActivation(policy, flows)
			} else {
				plan, err = firewall.PlanUFW(policy, flows)
			}
		}
		if plan == nil && err == nil {
			plan = []firewall.PlanEntry{}
		}
		observe(provisioning.UFWPlanFactID, "Panel firewall planner", plan, err)
		if err != nil {
			add(Check{ID: "ufw-plan", Title: "Требования VPN к UFW"}, err)
		}
		var verification strings.Builder
		for index, entry := range plan {
			check := Check{ID: fmt.Sprintf("ufw-plan:%d", index), Title: entry.Flow.String(), Detail: entry.Reason + ". " + entry.Detail, Status: "deferred"}
			args, commandErr := entry.AllowArguments()
			if commandErr != nil {
				check.Detail += ". " + commandErr.Error()
			} else if len(args) != 0 {
				command := "ufw --dry-run " + strings.Join(args, " ")
				check.Detail += ". Кандидат для проверки: " + command
				verification.WriteString("if " + command + " >/dev/null 2>&1; then :; else code=$?; printf '%s\\n' " +
					util.ShellQuote("UFW rejected candidate for "+entry.Flow.String()) + " >&2; exit \"$code\"; fi\n")
			}
			if entry.Blocked() {
				add(check, errors.New(check.Detail))
			} else {
				r.Checks = append(r.Checks, check)
			}
		}
		if verification.Len() != 0 && !newPackage {
			_, err := run(provisioning.ObservationContext(ctx), "PATH=/usr/sbin:$PATH\nexport LC_ALL=C\n"+verification.String())
			add(Check{ID: "ufw-dry-run", Title: "Проверка синтаксиса правил UFW"}, err)
		}
	}
}
