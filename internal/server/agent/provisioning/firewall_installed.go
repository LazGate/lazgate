package provisioning

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"laz/internal/common/firewall"
	"laz/internal/common/hostfirewall"
	"laz/internal/server/agent/provisioning/uninstall"
	"strings"
	"sync"
)

// HostActivationRequirements combines consumers already present on a VPS with
// destinations needed by the requested installation or update.
func HostActivationRequirements(ctx context.Context, run RunCommand, publicIPv6, outgoingIPv6, certificate bool, declared []hostfirewall.FirewallEndpoint, downloads []string) ([]firewall.Requirement, []error) {
	var flows []firewall.Requirement
	var problems []error
	web, err := InstalledWebFirewall(ctx, run, publicIPv6)
	if err != nil {
		problems = append(problems, err)
	} else {
		flows = append(flows, web...)
	}
	vpn, endpoints, issues := hostfirewall.InstalledVPNRequirements(ctx, run, publicIPv6, outgoingIPv6)
	flows = append(flows, vpn...)
	problems = append(problems, issues...)
	outbound, issues := hostfirewall.ObserveActivationEgress(ctx, run, certificate, append(endpoints, declared...), downloads, outgoingIPv6)
	flows = append(flows, outbound...)
	problems = append(problems, issues...)
	tuple, err := run(ObservationContext(ctx), ReadFirewallSSHConnection)
	if err == nil {
		var ssh firewall.Flow
		ssh, err = firewall.ManagementSSHFlow(tuple)
		if err == nil {
			flows = append(flows, firewall.Requirement{Flow: ssh, Reason: "Management SSH"})
		}
	}
	if err != nil {
		problems = append(problems, fmt.Errorf("management SSH: %w", err))
	}
	return flows, problems
}

var recoveryInspection = sync.OnceValue(func() string {
	lifecycle, _ := json.Marshal(uninstall.PythonSource())
	return "python3 - <<'LAZGATE_UFW_RECOVERY_INSPECTION'\nimport types\nlife=types.ModuleType('lifecycle')\nexec(" + string(lifecycle) + ",life.__dict__)\n" + firewall.ActivationSource + "\nprint(recovery_baseline(life))\nLAZGATE_UFW_RECOVERY_INSPECTION\n"
})

// InspectActivationRecovery checks the actual native UFW package and its kernel
// hooks. The digest also binds sysctl values that are outside the CLI rule plan.
func InspectActivationRecovery(ctx context.Context, run RunCommand) (string, error) {
	raw, err := run(ObservationContext(ctx), recoveryInspection())
	if err != nil {
		return "", err
	}
	digest := strings.TrimSpace(raw)
	decoded, err := hex.DecodeString(digest)
	if err != nil || len(decoded) != 32 {
		return "", fmt.Errorf("invalid UFW recovery baseline")
	}
	return digest, nil
}
