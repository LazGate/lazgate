package hostfirewall

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"

	"laz/internal/common/firewall"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
)

//go:embed native_path_probe.py
var nativePathProbe string

type nativeProbePlan struct {
	Component       string   `json:"component"`
	Checks          []string `json:"checks"`
	Address         string   `json:"address"`
	Port            int      `json:"port"`
	Transport       string   `json:"transport"`
	Auth            bool     `json:"auth"`
	Mode            string   `json:"auth_mode"`
	Direct          bool     `json:"-"`
	StatsAddress    string   `json:"-"`
	StatsSecret     string   `json:"-"`
	CertificatePath string   `json:"certificate,omitempty"`
}

func (p *nativeProbePlan) add(kind string, family firewall.Family) {
	check := fmt.Sprintf("%s/%d", kind, family)
	if !slices.Contains(p.Checks, check) {
		p.Checks = append(p.Checks, check)
	}
}
func masqueProbePlan(ctx context.Context, run RunCommand) (nativeProbePlan, error) {
	plan := nativeProbePlan{Component: "masque"}
	raw, err := ReadInstalledNetworkConfig(ctx, run, "masque", "masque.toml", "root")
	if err != nil {
		return plan, err
	}
	endpoint, err := masqueconfig.InstalledVerificationEndpoint([]byte(raw))
	if err != nil {
		return plan, err
	}
	plan.Address, plan.Port = endpoint.Address.Addr().String(), int(endpoint.Address.Port())
	plan.CertificatePath = endpoint.CertificatePath
	plan.Transport, plan.Auth, plan.Mode = string(endpoint.Transport), endpoint.Authenticate, string(endpoint.Mode)
	// Read transport switches from the actual service: shared egress flows in
	// the UFW plan can have been de-duplicated with another component.
	flows, _, err := masqueconfig.InstalledFirewallRequirements([]byte(raw))
	if err != nil {
		return plan, err
	}
	for _, flow := range flows {
		if flow.Direction == firewall.Outgoing {
			plan.add(string(flow.Transport), flow.Family)
		}
	}
	return plan, nil
}
func runNativeProbe(ctx context.Context, run RunCommand, p nativeProbePlan) (bool, error) {
	if len(p.Checks) == 0 {
		return true, nil
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return false, err
	}
	out, err := run(withActionName(ctx, "Verify VPN client exchange"), "python3 -I - "+util.ShellQuote(string(raw))+" <<'LAZGATE_NATIVE_PROBE'\n"+nativePathProbe+"\nLAZGATE_NATIVE_PROBE")
	if err != nil {
		return false, err
	}
	switch strings.TrimSpace(out) {
	case "VERIFIED":
		return true, nil
	case "UNAVAILABLE":
		return false, nil
	}
	return false, fmt.Errorf("invalid %s verification response", p.Component)
}
func hysteriaProbePlan(ctx context.Context, run RunCommand) (nativeProbePlan, error) {
	plan := nativeProbePlan{Component: "hysteria", Auth: true}
	raw, err := ReadInstalledNetworkConfig(ctx, run, "hysteria", "config.yaml", "hysteria")
	if err != nil {
		return plan, err
	}
	var c struct {
		Listen    string
		Stats     struct{ Listen, Secret string } `yaml:"trafficStats"`
		Outbounds []struct {
			Type   string
			Direct map[string]any
		}
	}
	if err = yaml.Unmarshal([]byte(raw), &c); err != nil {
		return plan, fmt.Errorf("invalid Hysteria configuration")
	}
	host, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return plan, fmt.Errorf("invalid Hysteria listener")
	}
	if host == "" || host == "0.0.0.0" {
		host = "127.0.0.1"
	} else if host == "::" {
		host = "::1"
	}
	plan.Address = host
	plan.Port, err = strconv.Atoi(port)
	plan.Direct = true
	for _, out := range c.Outbounds {
		if out.Type != "direct" {
			plan.Direct = false
		}
		for k := range out.Direct {
			if k != "mode" {
				plan.Direct = false
			}
		}
	}
	if err != nil {
		return plan, err
	}
	plan.StatsAddress, plan.StatsSecret = c.Stats.Listen, c.Stats.Secret
	global, err := run(ObservationContext(ctx), firewall.InspectPublicIPv6)
	if err != nil {
		return plan, err
	}
	v6 := strings.TrimSpace(global) == "GLOBAL6: yes"
	flows, err := InstalledHysteriaFlowsFromConfig(ctx, run, raw, v6, v6)
	if err != nil {
		return plan, err
	}
	for _, r := range flows {
		if r.Direction == firewall.Outgoing && r.Port == 0 {
			plan.add(string(r.Transport), r.Family)
		}
	}
	if len(plan.Checks) == 0 {
		plan.add("tcp", firewall.IPv4)
	}
	return plan, err
}

//go:embed proxy_egress_probe.py
var proxyEgressProbe string

func verifyDirectHysteriaEgress(ctx context.Context, run RunCommand, p nativeProbePlan) error {
	const unit = "hysteria-server.service"
	checks, _ := json.Marshal(p.Checks)
	script := "set -eu\nunit=" + unit + "\npid=$(systemctl show -p MainPID --value \"$unit\")\ntest \"$pid\" -gt 1\nnsenter --target \"$pid\" --net python3 -I - \"$pid\" " + util.ShellQuote(string(checks)) + " <<'LAZGATE_PROXY_EGRESS'\n" + proxyEgressProbe + "\nLAZGATE_PROXY_EGRESS\ntest \"$pid\" = \"$(systemctl show -p MainPID --value \"$unit\")\""
	_, err := run(withActionName(ctx, "Verify "+p.Component+" service egress: "+strings.Join(p.Checks, ", ")), script)
	return err
}

//go:embed masque_socket_probe.py
var masqueSocketProbe string

func verifyMasqueRelaySockets(ctx context.Context, run RunCommand, p nativeProbePlan) error {
	// Use the same IP parser as the FORWARD observer. Keep the two observation
	// windows separate: CONNECT-IP bytes must not satisfy a proxy check.
	checks, _ := json.Marshal(p.Checks)
	source := packetDecoder + "\n" + masqueSocketProbe
	out, err := run(withActionName(ctx, "Verify MASQUE CONNECT relay traffic"), "set -eu\npid=$(systemctl show -p MainPID --value laz-masque.service)\ntest \"$pid\" -gt 1\nnsenter --target \"$pid\" --net python3 -I - \"$pid\" "+util.ShellQuote(string(checks))+" <<'LAZGATE_MASQUE_RELAYS'\n"+source+"\nLAZGATE_MASQUE_RELAYS\ntest \"$pid\" = \"$(systemctl show -p MainPID --value laz-masque.service)\"")
	if err != nil {
		return err
	}
	return observationResult(out)
}
