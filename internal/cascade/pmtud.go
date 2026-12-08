package cascade

import (
	"context"
	"errors"
	"fmt"
	"os/exec"

	"laz/internal/common/firewall"
)

// These are the interfaces on the supported cascade paths, after routing
// and reverse NAT. The outer route is checked even with inner IPv6 disabled.
func pmtudPaths(config Snapshot, underlay tunnelPath, family firewall.Family) []firewall.PMTUDPath {
	var paths []firewall.PMTUDPath
	if int(family) == underlay.family {
		paths = append(paths,
			firewall.PMTUDPath{Direction: firewall.Incoming, Input: underlay.device},
			firewall.PMTUDPath{Direction: firewall.Outgoing, Output: underlay.device},
		)
	}
	if family == firewall.IPv6 && !config.IPv6 {
		return paths
	}
	local := false
	for _, src := range config.Sources {
		if src.Interface != "" {
			paths = append(paths,
				firewall.PMTUDPath{Direction: firewall.Routed, Input: src.Interface, Output: OutgoingInterface},
				firewall.PMTUDPath{Direction: firewall.Routed, Input: OutgoingInterface, Output: src.Interface},
				firewall.PMTUDPath{Direction: firewall.Outgoing, Output: src.Interface},
			)
		}
		local = local || src.LocalUser != ""
	}
	if local {
		paths = append(paths, firewall.PMTUDPath{Direction: firewall.Incoming, Input: OutgoingInterface})
	}
	return paths
}

func (r Runtime) verifyPMTUD(ctx context.Context, config Snapshot, underlay tunnelPath) error {
	var failures []error
	for _, check := range []struct {
		family firewall.Family
		binary string
		icmp   string
	}{
		{firewall.IPv4, "iptables", "fragmentation-needed"},
		{firewall.IPv6, "ip6tables", "packet-too-big"},
	} {
		paths := pmtudPaths(config, underlay, check.family)
		if len(paths) == 0 {
			continue
		}
		args := []string{"-w", "10", "-t", "filter", "-S"}
		raw, err := exec.CommandContext(ctx, check.binary, args...).Output()
		if err != nil {
			failures = append(failures, fmt.Errorf("PMTUD: cannot inspect IPv%d filter (%s -w 10 -t filter -S): %w", check.family, check.binary, err))
			continue
		}
		obstructions, err := firewall.InspectPMTUD(check.family, string(raw), paths)
		if err != nil {
			failures = append(failures, fmt.Errorf("PMTUD: %w", err))
			continue
		}
		seen := make(map[string]bool)
		for _, obstruction := range obstructions {
			key := fmt.Sprintf("%s/%t/%s", obstruction.Path.Direction, obstruction.Definite, obstruction.Rule)
			if seen[key] {
				continue
			}
			seen[key] = true
			path := obstruction.Path
			where := string(path.Direction)
			if path.Input != "" {
				where += " in=" + path.Input
			}
			if path.Output != "" {
				where += " out=" + path.Output
			}
			detail := fmt.Sprintf("IPv%d %s via %s in %s filter: %s", check.family, check.icmp, where, check.binary, obstruction.Rule)
			if obstruction.Definite {
				failures = append(failures, fmt.Errorf("PMTUD blocked: %s", detail))
			} else if r.Output != nil {
				_, _ = fmt.Fprintf(r.Output, "PMTUD possible obstruction: %s\n", detail)
			}
		}
	}
	return errors.Join(failures...)
}
