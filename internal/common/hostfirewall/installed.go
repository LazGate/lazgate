package hostfirewall

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"laz/internal/common/firewall"
	masqueconfig "laz/internal/common/protocol/masque/config"
)

// InstalledMasqueFirewall reads host configuration even when a different VPN
// is being installed. Only derived flows enter the accepted plan.
func InstalledMasqueFirewall(ctx context.Context, run RunCommand) ([]firewall.Requirement, error) {
	raw, err := ReadInstalledNetworkConfig(ctx, run, "masque", "masque.toml", "root")
	if err != nil || raw == "" {
		return nil, err
	}
	flows, pools, err := masqueconfig.InstalledFirewallRequirements([]byte(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid installed MASQUE configuration")
	}
	if len(pools) > 0 {
		routes, err := ParticipantVPNTransit(ctx, run, "masque0", pools)
		if err != nil {
			return nil, err
		}
		for _, route := range routes {
			flows = append(flows, firewall.Requirement{Flow: route, Reason: "Installed MASQUE transit"})
		}
	}
	return flows, nil
}

// InstalledAWGFirewall uses the active interface rather than the installation
// draft. The targeted awg query never reads peer or private keys.
func InstalledAWGFirewall(ctx context.Context, run RunCommand, publicIPv6 bool) ([]firewall.Requirement, error) {
	const read = `set -eu
if ! test -d /sys/class/net/awg0; then
 for path in /etc/amnezia/amneziawg/awg0.conf /etc/lazgate-amnezia-agent /var/lib/lazgate-amnezia-agent; do
  if test -e "$path" || test -L "$path"; then echo "Installed AmneziaWG interface awg0 is unavailable" >&2; exit 1; fi
 done
 exit 0
fi
awg show awg0 listen-port
ip -j address show dev awg0`
	raw, err := run(ObservationContext(ctx), read)
	if err != nil || raw == "" {
		return nil, err
	}
	portText, addresses, ok := strings.Cut(strings.TrimSpace(raw), "\n")
	port, err := strconv.ParseUint(strings.TrimSpace(portText), 10, 16)
	if !ok || err != nil || port == 0 {
		return nil, fmt.Errorf("invalid AmneziaWG listener on awg0")
	}
	var links []struct {
		Name      string `json:"ifname"`
		Addresses []struct {
			Scope     string `json:"scope"`
			Local     string `json:"local"`
			PrefixLen *int   `json:"prefixlen"`
		} `json:"addr_info"`
	}
	if err := json.Unmarshal([]byte(addresses), &links); err != nil || len(links) != 1 || links[0].Name != "awg0" || len(links[0].Addresses) == 0 {
		return nil, fmt.Errorf("missing AmneziaWG tunnel addresses")
	}
	var pools []netip.Prefix
	for _, item := range links[0].Addresses {
		if item.Scope != "global" {
			continue
		}
		ip, err := netip.ParseAddr(item.Local)
		if err != nil || item.PrefixLen == nil || *item.PrefixLen <= 0 || *item.PrefixLen > ip.BitLen() || ip.Is4In6() || !ip.IsGlobalUnicast() {
			return nil, fmt.Errorf("invalid AmneziaWG tunnel address")
		}
		pools = append(pools, netip.PrefixFrom(ip, *item.PrefixLen).Masked())
	}
	if len(pools) == 0 {
		return nil, fmt.Errorf("missing global AmneziaWG tunnel addresses")
	}
	routes, err := ParticipantVPNTransit(ctx, run, "awg0", pools)
	if err != nil {
		return nil, err
	}
	listener := firewall.Requirement{Flow: firewall.Flow{Family: firewall.IPv4, Direction: firewall.Incoming, Transport: firewall.UDP, Port: uint16(port)}, Reason: "Installed AmneziaWG listener"}
	flows := []firewall.Requirement{listener}
	if publicIPv6 {
		listener.Family = firewall.IPv6
		flows = append(flows, listener)
	}
	for _, route := range routes {
		flows = append(flows, firewall.Requirement{Flow: route, Reason: "Installed AmneziaWG transit"})
	}
	return flows, nil
}

// InspectNewPackagePolicy is read-only. Verify the plan again against the actual
// installed package before writing any rule.
func InspectNewPackagePolicy(ctx context.Context, run RunCommand) (firewall.UFWPolicy, error) {
	script := "set -eu\npython3 - <<'LAZGATE_UFW_PACKAGE'\n" + firewall.ActivationSource + "\ncheck_package_install()\nLAZGATE_UFW_PACKAGE\n" + firewall.InspectPublicIPv6
	raw, err := run(ObservationContext(ctx), script)
	if err != nil {
		return firewall.UFWPolicy{}, err
	}
	switch strings.TrimSpace(raw) {
	case "GLOBAL6: no":
		return firewall.NewPackagePolicy(false), nil
	case "GLOBAL6: yes":
		return firewall.NewPackagePolicy(true), nil
	default:
		return firewall.UFWPolicy{}, fmt.Errorf("cannot determine public IPv6 for UFW package plan")
	}
}

func InstalledVPNRequirements(ctx context.Context, run RunCommand, publicIPv6, outgoingIPv6 bool) ([]firewall.Requirement, []FirewallEndpoint, []error) {
	var flows []firewall.Requirement
	var problems []error
	collect := func(component string, observe func() ([]firewall.Requirement, error)) {
		entries, err := observe()
		if err != nil {
			problems = append(problems, err)
			return
		}
		for _, entry := range entries {
			if component != "" && (entry.Direction == firewall.Incoming || entry.Direction == firewall.Routed) {
				entry.Component = component
			}
			flows = append(flows, entry)
		}
	}
	collect("shoes", func() ([]firewall.Requirement, error) {
		flows, _, err := InstalledShoes(ctx, run, publicIPv6, outgoingIPv6)
		return flows, err
	})
	collect("masque", func() ([]firewall.Requirement, error) { return InstalledMasqueFirewall(ctx, run) })
	collect("amnezia", func() ([]firewall.Requirement, error) { return InstalledAWGFirewall(ctx, run, publicIPv6) })
	collect("hysteria", func() ([]firewall.Requirement, error) {
		return InstalledHysteriaFlows(ctx, run, publicIPv6, outgoingIPv6)
	})
	endpoints, err := InstalledAgentEndpoints(ctx, run)
	if err != nil {
		problems = append(problems, err)
	}
	return flows, endpoints, problems
}
