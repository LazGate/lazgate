package provisioning

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"laz/internal/common/firewall"
)

const (
	UFWPolicyFactID   = "ufw_policy"
	UFWPlanFactID     = "ufw_plan"
	UFWHostPlanFactID = "ufw_host_plan"
	UFWRecoveryFactID = "ufw_recovery_baseline"
)

type UFWPolicyFact struct {
	EnableUFW          bool                          `json:"enable_ufw,omitempty"`
	ConfiguredDefaults map[firewall.Direction]string `json:"configured_defaults,omitempty"`
	Mode               firewall.UFWMode              `json:"mode"`
	Fingerprint        string                        `json:"fingerprint"`
	IPv6               bool                          `json:"ipv6"`
	GlobalIPv6         bool                          `json:"global_ipv6"`
}

// acceptedUFWFact reads the accepted installation evidence regardless of age.
// The executor proves freshness on the host instead of inferring it from a TTL.
func acceptedUFWFact(ctx context.Context, id string, value any) (bool, error) {
	snapshot := AcceptedSnapshot(ctx)
	if snapshot == nil {
		return false, nil
	}
	for _, fact := range snapshot.Facts {
		if fact.ID != id {
			continue
		}
		if (fact.Status != FactConfirmed && fact.Status != FactStale) ||
			json.Unmarshal(fact.Value, value) != nil || string(fact.Value) == "null" {
			return false, fmt.Errorf("UFW: недействительный результат предварительной проверки %s", id)
		}
		return true, nil
	}
	return false, nil
}

// recheckUFWPolicy verifies the preflight observation before bootstrap changes
// the host. A digest keeps the actual rules and their comments out of the
// operation journal.
func recheckUFWPolicy(ctx context.Context, run RunCommand) error {
	var accepted UFWPolicyFact
	found, err := acceptedUFWFact(ctx, UFWPolicyFactID, &accepted)
	if err != nil || !found {
		return err
	}
	script := firewall.InspectActiveUFWFingerprint
	if accepted.EnableUFW {
		script = firewall.InspectUFWFingerprint
	}
	out, err := run(WithActionName(ctx, "Compare UFW policy with preflight"), script)
	if err != nil {
		return fmt.Errorf("повторное обследование UFW: %w", err)
	}
	digest, _, _ := strings.Cut(strings.TrimSpace(out), " ")
	raw, err := hex.DecodeString(digest)
	if err != nil || len(raw) != 32 {
		return fmt.Errorf("повторное обследование UFW вернуло некорректный отпечаток")
	}
	if digest != accepted.Fingerprint {
		if accepted.EnableUFW && accepted.Mode != firewall.UFWActive {
			actual, err := ObserveUFWForApply(ctx, run)
			if err != nil {
				return err
			}
			if actual.Mode != accepted.Mode {
				return nil
			}
		}
		return fmt.Errorf("состояние или правила UFW изменились после предварительной проверки; повторите обследование")
	}
	if accepted.EnableUFW && accepted.Mode == firewall.UFWInactive {
		var baseline string
		has, err := acceptedUFWFact(ctx, UFWRecoveryFactID, &baseline)
		if err != nil {
			return err
		}
		if !has || baseline == "" {
			return fmt.Errorf("missing accepted UFW recovery baseline")
		}
		current, err := InspectActivationRecovery(ctx, run)
		if err != nil {
			return err
		}
		if current != baseline {
			return fmt.Errorf("UFW recovery state changed after review")
		}
	}
	return nil
}

// ObserveUFWForApply checks the accepted installation mode before selecting
// either the UFW or native path. Settings operations have no installation plan.
func ObserveUFWForApply(ctx context.Context, run RunCommand) (firewall.UFWPolicy, error) {
	inspection := firewall.InspectUFWPolicy
	if AcceptedSnapshot(ctx) != nil {
		inspection = firewall.InspectActiveUFWPolicy
	}
	out, err := run(ObservationContext(ctx), inspection)
	if err != nil {
		return firewall.UFWPolicy{}, err
	}
	policy, err := firewall.ParseUFWPolicy(out)
	if err != nil {
		return firewall.UFWPolicy{}, err
	}
	var accepted UFWPolicyFact
	found, err := acceptedUFWFact(ctx, UFWPolicyFactID, &accepted)
	if err != nil {
		return firewall.UFWPolicy{}, err
	}
	if found && accepted.EnableUFW && accepted.Mode == firewall.UFWAbsent && policy.Mode == firewall.UFWAbsent {
		// Before the package stage there are no physical rule tables. The accepted
		// IPv6 and default policy fields describe the package that will be installed.
		return policy, nil
	}
	if found && accepted.Mode != policy.Mode {
		if !accepted.EnableUFW || accepted.Mode == firewall.UFWActive {
			return firewall.UFWPolicy{}, fmt.Errorf("UFW: режим изменился после предварительной проверки (%s → %s)", accepted.Mode, policy.Mode)
		}
		if err := verifyActivationReceipt(ctx, run, policy.Mode); err != nil {
			return firewall.UFWPolicy{}, err
		}
		if policy.Mode == firewall.UFWInactive {
			return policy, nil
		}
	}
	if found && (accepted.IPv6 != policy.IPv6 || accepted.GlobalIPv6 != policy.GlobalIPv6) {
		return firewall.UFWPolicy{}, fmt.Errorf("UFW: доступность IPv6 изменилась после предварительной проверки; повторите обследование")
	}
	return policy, nil
}

// A mode change is accepted only when this operation recorded its outcome.
func verifyActivationReceipt(ctx context.Context, run RunCommand, mode firewall.UFWMode) error {
	stage, _ := ctx.Value(stageContextKey{}).(*stageContext)
	if stage == nil || stage.Operation.IsZero() {
		return fmt.Errorf("missing UFW activation operation")
	}
	id := stage.Operation.String()
	script := fmt.Sprintf(`python3 - '%s' '%s' <<'PY'
import json,os,stat,sys
op,mode=sys.argv[1:]
path='/var/lib/lazgate-provisioning/'+op+'/firewall/ufw.json'
with os.fdopen(os.open(path,os.O_RDONLY|os.O_NOFOLLOW)) as src:
    st=os.fstat(src.fileno())
    if not stat.S_ISREG(st.st_mode) or st.st_uid or st.st_mode & 0o077: raise RuntimeError('Unsafe UFW receipt')
    receipt=json.load(src)
if receipt.get('operation')!=op or receipt.get('phase') not in {'active':['confirmed'],'inactive':['rolled_back']}.get(mode,[]): raise RuntimeError('UFW activation has no matching receipt')
PY`, id, mode)
	_, err := run(ObservationContext(ctx), script)
	return err
}

func ufwExecutionPlan(ctx context.Context, policy firewall.UFWPolicy, requirements []firewall.Requirement) (plan, observed []firewall.PlanEntry, err error) {
	observed, err = firewall.PlanUFW(policy, requirements)
	if err != nil {
		return nil, nil, err
	}
	var accepted UFWPolicyFact
	hasPolicy, err := acceptedUFWFact(ctx, UFWPolicyFactID, &accepted)
	if err != nil {
		return nil, nil, err
	}
	var prepared []firewall.PlanEntry
	found, err := acceptedUFWFact(ctx, UFWPlanFactID, &prepared)
	if err != nil {
		return nil, nil, err
	}
	if !found && !hasPolicy {
		return observed, observed, nil
	}
	if !found || !hasPolicy || (accepted.Mode != policy.Mode && !(accepted.EnableUFW && policy.Mode == firewall.UFWActive)) {
		return nil, nil, fmt.Errorf("UFW: отсутствует актуальный план предварительной проверки")
	}
	byFlow := make(map[firewall.Flow]firewall.PlanEntry, len(prepared))
	for _, entry := range prepared {
		byFlow[entry.Flow] = entry
	}
	for _, current := range observed {
		entry, ok := byFlow[current.Flow]
		if !ok {
			return nil, nil, fmt.Errorf("UFW: %s отсутствует в подготовленном плане; повторите обследование", current.Flow)
		}
		// A previously missing rule can now be present after an interrupted
		// or completed stage. The executor must verify this installation's
		// durable intent before interpreting that change as its own.
		ownRetry := entry.NeedsAllow() && (current.IsAllowPresent() || current.NeedsRecovery())
		if entry.Disposition != current.Disposition && !ownRetry {
			return nil, nil, fmt.Errorf("UFW: план для %s устарел: %s; повторите обследование", current.Flow, current.Detail)
		}
		plan = append(plan, entry)
	}
	return plan, observed, nil
}

// CheckUFWOutboundRequirements evaluates the active policy without modifying
// it. An outbound proxy requirement is intentionally never widened to an
// automatic allow for other processes.
func CheckUFWOutboundRequirements(ctx context.Context, run RunCommand, requirements []firewall.Requirement) error {
	if len(requirements) == 0 {
		return nil
	}
	raw, err := run(ObservationContext(ctx), firewall.InspectActiveUFWPolicy)
	if err != nil {
		return fmt.Errorf("обследование исходящей политики UFW: %w", err)
	}
	policy, err := firewall.ParseUFWPolicy(raw)
	if err != nil || policy.Mode != firewall.UFWActive {
		return err
	}
	plan, err := firewall.PlanUFW(policy, requirements)
	if err != nil {
		return err
	}
	for _, entry := range plan {
		if entry.Blocked() {
			return fmt.Errorf("UFW для %s: %s (%s)", entry.Flow, entry.Detail, entry.Reason)
		}
	}
	return nil
}

// HostActivationFacts returns only the plan for services already on the host.
func HostActivationFacts(ctx context.Context) (UFWPolicyFact, []firewall.PlanEntry, string, error) {
	var fact UFWPolicyFact
	var entries []firewall.PlanEntry
	var baseline string
	found, err := acceptedUFWFact(ctx, UFWPolicyFactID, &fact)
	if err != nil || !found || !fact.EnableUFW || fact.Mode == firewall.UFWActive {
		return fact, nil, "", err
	}
	found, err = acceptedUFWFact(ctx, UFWHostPlanFactID, &entries)
	if err != nil || !found || len(entries) == 0 {
		return fact, nil, "", fmt.Errorf("missing accepted host UFW plan")
	}
	if fact.Mode == firewall.UFWInactive {
		found, err = acceptedUFWFact(ctx, UFWRecoveryFactID, &baseline)
		if err != nil || !found || baseline == "" {
			return fact, nil, "", fmt.Errorf("missing accepted UFW recovery baseline")
		}
	}
	return fact, entries, baseline, nil
}
