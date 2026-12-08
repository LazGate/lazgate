package preflight

import (
	"context"
	"errors"
	"fmt"
	"laz/internal/common/util"
	"net"
	"net/netip"
	"strconv"
	"strings"

	"laz/internal/common/firewall"
	"laz/internal/server/agent/provisioning"
)

// FirewallListener describes a protocol listener before the host's public
// address families are known.
type FirewallListener struct {
	Transport firewall.Transport
	Address   string
	Reason    string
}

type FirewallRequirements struct {
	Endpoints       []provisioning.FirewallEndpoint
	DownloadURLs    []string
	Listeners       []FirewallListener
	SharedListeners []FirewallListener
	Flows           []firewall.Requirement
	IPv6Flows       []firewall.Requirement
	ProxyTransports []firewall.Transport
}

func (r FirewallRequirements) flows(globalIPv6, outgoingIPv6 bool) ([]firewall.Requirement, error) {
	out := append([]firewall.Requirement(nil), r.Flows...)
	families := []firewall.Family{firewall.IPv4}
	if globalIPv6 {
		families = append(families, firewall.IPv6)
	}
	for _, l := range r.Listeners {
		host, portText, err := net.SplitHostPort(l.Address)
		if err != nil {
			return nil, fmt.Errorf("адрес listener %q: %w", l.Address, err)
		}
		port, err := strconv.ParseUint(portText, 10, 16)
		if err != nil || port == 0 {
			return nil, fmt.Errorf("некорректный порт listener %q", l.Address)
		}
		listenerFamilies := families
		var destination netip.Prefix
		if host != "" {
			addr, err := netip.ParseAddr(host)
			if err != nil {
				return nil, fmt.Errorf("не удалось определить привязку listener %q", l.Address)
			}
			addr = addr.Unmap()
			if addr.IsLoopback() {
				continue
			}
			if addr.Is4() {
				listenerFamilies = []firewall.Family{firewall.IPv4}
			} else {
				listenerFamilies = []firewall.Family{firewall.IPv6}
			}
			if !addr.IsUnspecified() {
				destination = netip.PrefixFrom(addr.WithZone(""), addr.BitLen())
			}
		}
		for _, family := range listenerFamilies {
			out = append(out, firewall.Requirement{
				Flow:   firewall.Flow{Family: family, Direction: firewall.Incoming, Transport: l.Transport, Port: uint16(port), Destination: destination},
				Reason: l.Reason,
			})
		}
	}
	if outgoingIPv6 {
		out = append(out, r.IPv6Flows...)
	}
	out = append(out, firewall.ProxyEgressRequirements(r.ProxyTransports, outgoingIPv6)...)

	return out, nil
}

func checkUFW(ctx context.Context, r *Report, p Installation, outgoingIPv6 bool, run provisioning.RunCommand, observe func(string, string, any, error)) {
	add := func(c Check, e error) { r.Add(c, e, p.SSH.Password) }
	out, e := run(provisioning.ObservationContext(ctx), firewall.InspectUFWPolicy)
	var policy firewall.UFWPolicy
	if e == nil {
		policy, e = firewall.ParseUFWPolicy(out)
	}
	observe(provisioning.UFWPolicyFactID, "SSH UFW CLI configuration and active iptables", provisioning.UFWPolicyFact{
		Mode: policy.Mode, Fingerprint: fmt.Sprintf("%x", policy.Fingerprint), IPv6: policy.IPv6, GlobalIPv6: policy.GlobalIPv6,
	}, e)
	check := Check{ID: "ufw-policy", Title: "Состояние и правила UFW"}
	switch policy.Mode {
	case firewall.UFWAbsent:
		check.Detail = "UFW отсутствует."
	case firewall.UFWInactive:
		check.Detail = "UFW выключен. Проверены постоянные правила; подготовка разрешений listeners не включает UFW."
	case firewall.UFWActive:
		check.Detail = "UFW активен. Проверены правила UFW CLI и их наличие в активной таблице фильтрации."
	}
	add(check, e)
	if e == nil && policy.Mode == firewall.UFWAbsent {
		observe(provisioning.UFWPlanFactID, "LazGate firewall planner", []firewall.PlanEntry{}, nil)
	}
	if e == nil && policy.Mode != firewall.UFWAbsent {
		_, hooksErr := run(provisioning.ObservationContext(ctx), firewall.CheckStockUFWHooks)
		add(Check{ID: "ufw-hooks", Title: "Совместимость системных hooks UFW"}, hooksErr)
		sshIP, _ := netip.ParseAddr(p.SSH.Host)
		flows, err := p.Firewall.flows(policy.GlobalIPv6 || sshIP.Is6() && !sshIP.Is4In6(), outgoingIPv6)
		if err == nil {
			requirements := make([]firewall.Requirement, 0, len(flows))
			for _, req := range flows {
				if req.Direction != firewall.Routed || req.Output != "" {
					requirements = append(requirements, req)
					continue
				}
				routes, routeErr := provisioning.VPNTransit(ctx, run, req.Input, []netip.Prefix{req.Source}, "")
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
		egress, problems := provisioning.ObserveInstallationEgress(ctx, run, p.Certificate, p.Firewall.Endpoints, p.Firewall.DownloadURLs)
		flows = append(flows, egress...)
		for index, problem := range problems {
			check := Check{ID: fmt.Sprintf("ufw-egress:%d", index), Title: "Определение исходящих соединений", Detail: problem.Error(), Status: "deferred"}
			if policy.RestrictedOutput() {
				add(check, problem)
			} else {
				r.Checks = append(r.Checks, check)
			}
		}
		var plan []firewall.PlanEntry
		if err == nil {
			plan, err = firewall.PlanUFW(policy, flows)
		}
		if plan == nil && err == nil {
			plan = []firewall.PlanEntry{}
		}
		observe(provisioning.UFWPlanFactID, "LazGate firewall planner", plan, err)
		if err != nil {
			add(Check{ID: "ufw-plan", Title: "Требования VPN к UFW"}, err)
		}
		var verification strings.Builder
		for index, entry := range plan {
			check := Check{ID: fmt.Sprintf("ufw-plan:%d", index), Title: entry.Flow.String(), Detail: entry.Reason + ". " + entry.Detail, Status: "deferred"}
			if policy.Mode == firewall.UFWInactive && entry.Direction != firewall.Incoming {
				check.Detail += ". UFW выключен; перед включением необходима проверка транзита и исходящих соединений."
				r.Checks = append(r.Checks, check)
				continue
			}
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
		if verification.Len() != 0 {
			_, err := run(provisioning.ObservationContext(ctx), "PATH=/usr/sbin:$PATH\nexport LC_ALL=C\n"+verification.String())
			add(Check{ID: "ufw-dry-run", Title: "Проверка синтаксиса правил UFW"}, err)
		}
	}
}
