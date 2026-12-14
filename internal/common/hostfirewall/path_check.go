package hostfirewall

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
)

//go:embed ip_packet.py
var packetDecoder string

//go:embed transit_probe.py
var transitProbe string

type UnobservedTraffic struct{ Paths string }

func (e *UnobservedTraffic) Error() string {
	return "No bidirectional traffic observed during verification: " + e.Paths
}

func observeWithProbes(ctx context.Context, run RunCommand, paths []firewall.Requirement, active *nativeProbePlan) error {
	if len(paths) == 0 {
		return nil
	}
	raw, err := json.Marshal(paths)
	if err != nil {
		return err
	}
	plan, _ := json.Marshal(active)
	// The packet observer arms its sockets before starting any test clients.
	nativeSource, _ := json.Marshal(nativePathProbe)
	out, err := run(ctx, "python3 -I - "+util.ShellQuote(string(raw))+" 12 "+util.ShellQuote(string(plan))+" <<'LAZGATE_TRAFFIC'\nNATIVE_PROBE = "+string(nativeSource)+"\n"+packetDecoder+"\n"+transitProbe+"\nLAZGATE_TRAFFIC")
	if err != nil {
		return err
	}
	return observationResult(out)
}

func observationResult(out string) error {
	status := strings.TrimSpace(out)
	if paths, ok := strings.CutPrefix(status, "UNVERIFIED "); ok && strings.TrimSpace(paths) != "" && !strings.ContainsAny(paths, "\r\n") {
		return &UnobservedTraffic{paths}
	}
	if status != "VERIFIED" {
		return fmt.Errorf("invalid traffic verification result")
	}
	return nil
}

// VerifyRunningTransit is called while the local rollback timer is still armed.
func VerifyRunningTransit(ctx context.Context, run RunCommand, reqs []firewall.Requirement) error {
	var routes []firewall.Requirement
	for _, r := range reqs {
		if r.Direction == firewall.Routed {
			routes = append(routes, r)
		}
	}
	if err := VerifyCascadeExit(ctx, run, reqs); err != nil {
		return err
	}
	return ObserveVPNPackets(withActionName(ctx, "Verify bidirectional VPN forwarding"), run, routes)
}

func ObserveVPNPackets(ctx context.Context, run RunCommand, paths []firewall.Requirement) error {
	var active *nativeProbePlan
	for _, route := range paths {
		if route.Direction != firewall.Routed || route.Component != "masque" {
			continue
		}
		if active == nil {
			p, err := masqueProbePlan(ctx, run)
			if err != nil {
				return err
			}
			p.Checks = nil
			active = &p
		}
		active.add("ip", route.Family)
	}
	return observeWithProbes(ctx, run, paths, active)
}

func VerifyCascadeExit(ctx context.Context, run RunCommand, reqs []firewall.Requirement) error {
	if !slices.ContainsFunc(reqs, func(r firewall.Requirement) bool { return r.Reason == "Installed Hysteria 2 cascade exit" }) {
		return nil
	}
	_, err := run(withActionName(ctx, "Verify authenticated Hysteria cascade egress"), "timeout 20 hysteria -c /etc/hysteria/lazgate-cascade-client.yaml ping 1.1.1.1:443 >/dev/null 2>&1 || { echo 'Cascade authentication or outgoing connection check failed' >&2; exit 1; }")
	return err
}

// VerifyInstalledTraffic keeps checking proxy modes even on an idle routed path.
func VerifyInstalledTraffic(ctx context.Context, run RunCommand, requirements []firewall.Requirement) error {
	transit := VerifyRunningTransit(ctx, run, requirements)
	idle, ok := transit.(*UnobservedTraffic)
	if transit != nil && !ok {
		return transit
	}
	proxy := VerifyExistingProxyTraffic(ctx, run, requirements)
	if missing, ok := proxy.(*UnobservedTraffic); ok && idle != nil {
		return &UnobservedTraffic{Paths: idle.Paths + ", " + missing.Paths}
	}
	if proxy != nil {
		return proxy
	}
	return transit
}
