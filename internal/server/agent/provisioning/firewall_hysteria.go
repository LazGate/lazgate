package provisioning

import (
	"context"
	"fmt"
	"net/netip"
	"strings"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
)

func EnsureHysteriaBoundWebUFW(ctx context.Context, run RunCommand, installation util.UUID, bind string, port int) error {
	flow, needed, err := BoundUFWListenerFlow(bind, firewall.TCP, port)
	if err != nil || !needed {
		return err
	}
	policy, err := hysteriaWebPolicy(ctx, run)
	if err != nil || policy.Mode == firewall.UFWAbsent {
		return err
	}
	if flow.Destination.IsValid() {
		wildcard := flow
		wildcard.Destination = netip.Prefix{}
		policy, _, err = projectHysteriaWebRule(ctx, run, installation, policy, wildcard)
		if err != nil {
			return err
		}
	}
	return ensureUFWRules(ctx, run, run, uninstall.Hysteria, installation, policy,
		[]firewall.Requirement{{Flow: flow, Reason: "explicit Hysteria listener binding"}}, "rebind")
}

func hysteriaWebPolicy(ctx context.Context, run RunCommand) (firewall.UFWPolicy, error) {
	out, err := run(ObservationContext(ctx), firewall.InspectUFWPolicy)
	if err != nil {
		return firewall.UFWPolicy{}, err
	}
	policy, err := firewall.ParseUFWPolicy(out)
	if err != nil || policy.Mode == firewall.UFWAbsent {
		return policy, err
	}
	_, err = run(ObservationContext(ctx), firewall.CheckStockUFWHooks)
	return policy, err
}

func projectHysteriaWebRule(ctx context.Context, run RunCommand, installation util.UUID, policy firewall.UFWPolicy, flow firewall.Flow) (firewall.UFWPolicy, bool, error) {
	if _, ok := policy.RuleFileDigest(flow.Family); !ok {
		return policy, false, nil
	}
	procedure, err := uninstall.UFWFlowProcedure(uninstall.Hysteria, installation, flow, "inspect-established", [32]byte{}, util.UUID{})
	if err != nil {
		return policy, false, err
	}
	out, err := run(ctx, "set -eu\n"+uninstall.PrepareInstallationScript(uninstall.Hysteria, installation)+procedure)
	if err != nil {
		return policy, false, err
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	switch lines[len(lines)-1] {
	case "LAZGATE_UFW_RECORD absent":
		return policy, false, nil
	case "LAZGATE_UFW_RECORD present":
		projected, err := policy.WithoutListener(flow)
		return projected, true, err
	default:
		return policy, false, fmt.Errorf("не удалось подтвердить принадлежащее LazGate правило %s", flow)
	}
}
