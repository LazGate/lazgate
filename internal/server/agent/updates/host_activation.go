package updates

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/common/hostfirewall"
	"maps"
	"reflect"
	"slices"
	"strings"

	"laz/internal/common/firewall"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
)

//go:embed host_ufw.py
var hostWorker string

// ActivateHost is the pre-step shared by installation and update. Each call to
// run must open a new management connection; normal component work starts only
// after confirmation or a verified rollback.
func ActivateHost(ctx context.Context, id util.UUID, mode firewall.UFWMode, review *FirewallReview, run provisioning.RunCommand, verify func(context.Context) error) error {
	if review == nil || mode == firewall.UFWActive {
		return nil
	}
	if id.IsZero() || len(review.Blockers) > 0 || len(review.Entries) == 0 {
		return fmt.Errorf("incomplete host UFW plan")
	}
	dir := "/var/lib/lazgate-provisioning/" + id.String() + "/firewall"
	plan := Plan{ID: id, Inventory: Inventory{UFWMode: mode}, Firewall: review}
	if err := publishHostStep(provisioning.WithActionName(ctx, "Upload the UFW activation plan and worker"), run, dir, plan); err != nil {
		return err
	}
	control := func(ctx context.Context, action string) (string, error) {
		raw, err := run(ctx, "/usr/bin/python3 "+util.ShellQuote(dir+"/worker.py")+" "+action)
		if err != nil {
			return "", err
		}
		fields := strings.Fields(raw)
		if len(fields) == 0 {
			return "", fmt.Errorf("missing activation receipt")
		}
		return fields[len(fields)-1], nil
	}
	if mode == firewall.UFWAbsent {
		status, err := control(provisioning.WithActionName(ctx, "Install the UFW package"), "ufw-package")
		if err != nil {
			return err
		}
		if status != "transaction_started" {
			if _, err := run(provisioning.ObservationContext(ctx), firewall.CheckStockUFWHooks); err != nil {
				return err
			}
			raw, err := run(provisioning.ObservationContext(ctx), firewall.InspectUFWPolicy)
			if err != nil {
				return err
			}
			physical, err := firewall.ParseUFWPolicy(raw)
			if err != nil {
				return err
			}
			if physical.Mode != firewall.UFWInactive || !maps.Equal(physical.ConfiguredDefaults, review.Policies) {
				return fmt.Errorf("installed UFW defaults differ from the reviewed package plan")
			}
			var req []firewall.Requirement
			for _, e := range review.Entries {
				req = append(req, e.Requirement)
			}
			entries, err := firewall.PlanActivation(physical, req)
			if err != nil {
				return err
			}
			if !slices.Equal(entries, review.Entries) {
				return fmt.Errorf("installed UFW rules differ from the reviewed package plan")
			}
		}
	}
	return confirmHostFirewall(ctx, id, plan, run, control, verify)
}

func publishHostStep(ctx context.Context, run provisioning.RunCommand, dir string, plan Plan) error {
	raw, err := json.Marshal(plan)
	if err != nil {
		return err
	}
	inspect, _ := json.Marshal(firewall.InspectUFW)
	files, _ := json.Marshal(map[string]string{"plan.json": string(raw), "worker.py": "INSPECT_UFW = " + string(inspect) + "\n" + hostWorker, "ufw_transaction.py": firewall.ActivationSource, "lifecycle.py": uninstall.PythonSource()})
	// All four files are published together. A lost SSH acknowledgement can reuse
	// the saved worker without replacing the executable used by its watchdog.
	encoded, _ := json.Marshal(string(files))
	source := `import json,os,sys,types,tempfile
from pathlib import Path
files=json.loads(` + string(encoded) + `)
life=types.ModuleType('lifecycle')
exec(files['lifecycle.py'],life.__dict__)
dst=Path(sys.argv[1])
with life.locked():
    life.safe(str(dst))
    if dst.exists():
        if (dst/'plan.json').read_text()!=files['plan.json']:
            raise RuntimeError('Conflicting saved UFW plan for this operation')
    else:
        if os.path.lexists('/var/lib/lazgate/update-block.json'):
            raise RuntimeError('Another host operation is in progress')
        life.private_directory(str(dst.parent))
        with tempfile.TemporaryDirectory(dir=dst.parent) as tmp:
            stage=Path(tmp)/'firewall'
            for name,body in files.items(): life.atomic(str(stage/name),body.encode())
            os.rename(stage,dst)
            fd=os.open(dst.parent,os.O_DIRECTORY)
            try: os.fsync(fd)
            finally: os.close(fd)
`
	_, err = run(ctx, pythonScript(source, dir))
	return err
}

func ActivateInstallationHost(ctx context.Context, id util.UUID, run provisioning.RunCommand, exchange provisioning.AgentExchange) (string, error) {
	fact, entries, baseline, err := provisioning.HostActivationFacts(ctx)
	if err != nil || !fact.EnableUFW || fact.Mode == firewall.UFWActive {
		return "", err
	}
	review := &FirewallReview{Policies: fact.ConfiguredDefaults, RecoveryBaseline: baseline, Entries: entries}
	var components []Installed
	if slices.ContainsFunc(entries, func(e firewall.PlanEntry) bool { return e.Component != "" && e.NeedsAllow() }) {
		life, _ := json.Marshal(uninstall.PythonSource())
		raw, err := run(provisioning.ObservationContext(ctx), pythonScript("import types,json\nlife=types.ModuleType('lifecycle')\nexec("+string(life)+",life.__dict__)\nprint(json.dumps([{'component':k+'-agent','installation_id':v['installation_id']} for k,v in life.registry()['components'].items() if k in life.PROFILES and v.get('installation_id') and v.get('origin')=='lazgate']))"))
		if err != nil {
			return "", err
		}
		if err = json.Unmarshal([]byte(raw), &components); err != nil {
			return "", err
		}
	}
	if err := planFirewallChanges(review, components); err != nil {
		return "", err
	}
	err = ActivateHost(ctx, id, fact.Mode, review, run, func(ctx context.Context) error {
		if err := checkHostSockets(ctx, run, entries, fact.GlobalIPv6); err != nil {
			return err
		}
		return provisioning.VerifyAgentEgress(ctx, run, exchange)
	})
	var restored *FirewallRestoredError
	if errors.As(err, &restored) {
		return restored.Error(), provisioning.RecordFirewallRollback(ctx, id, restored.Error())
	}
	if err != nil {
		return "", err
	}
	for _, entry := range entries {
		name := "UFW permission already in effect"
		if entry.NeedsAllow() {
			name = "Installation UFW permission confirmed"
		}
		if err := provisioning.RecordFirewallResult(ctx, name, entry); err != nil {
			return "", err
		}
	}
	return "UFW enabled and verified", nil
}

func checkHostSockets(ctx context.Context, run provisioning.RunCommand, entries []firewall.PlanEntry, ipv6 bool) error {
	req := make([]firewall.Requirement, 0, len(entries))
	for _, entry := range entries {
		req = append(req, entry.Requirement)
	}
	return hostfirewall.CheckActivationSockets(ctx, run, req, ipv6)
}

// InventoryAfterActivation permits precisely the UFW mode transition. Both
// fingerprints are derived from one host observation while holding its lock.
func (s *Service) InventoryAfterActivation(ctx context.Context, node, operation util.UUID, before Inventory) (Inventory, error) {
	source := strings.Replace(executorSource, "if __name__ == '__main__':\n    main()", "", 1)
	lifecycle, _ := json.Marshal(uninstall.PythonSource())
	script := "import types,sys\nlifecycle=types.ModuleType('lifecycle')\nexec(" + string(lifecycle) + ",lifecycle.__dict__)\nsys.modules['lifecycle']=lifecycle\n" + source + "\nwith life.locked(): print(json.dumps(inventory(previous_ufw=sys.argv[1],activation_id=sys.argv[2])))"
	raw, err := s.Run(ctx, node, pythonScript(script, string(before.UFWMode), operation.String()))
	if err != nil {
		return Inventory{}, err
	}
	var result struct {
		Reviewed Inventory
		Actual   Inventory
	}
	if err = json.Unmarshal([]byte(raw), &result); err != nil {
		return Inventory{}, err
	}
	if before.HostID.IsZero() || before.Fingerprint.IsZero() || !reflect.DeepEqual(result.Reviewed, before) {
		return Inventory{}, fmt.Errorf("host changed during UFW activation; review a new plan")
	}
	return result.Actual, nil
}

func (s *Service) VerifyCurrentHost(ctx context.Context, node util.UUID, p Plan) error {
	run := func(ctx context.Context, script string) (string, error) { return s.Run(ctx, node, script) }
	if err := checkHostSockets(ctx, run, p.Firewall.Entries, slices.ContainsFunc(p.Firewall.Entries, func(e firewall.PlanEntry) bool { return e.Family == firewall.IPv6 && e.Direction == firewall.Incoming })); err != nil {
		return err
	}
	base, err := s.Source.URL(p.Release.Version)
	if err != nil {
		return err
	}
	if err := hostfirewall.VerifyActivationEgress(ctx, run, base+"/"+manifestName(p.Release.Version)); err != nil {
		return err
	}
	return provisioning.VerifyAgentEgress(ctx, run, s.AgentExchange)
}

func updatedVPNComponents(p Plan) []string {
	var names []string
	add := func(c Component) {
		name := map[Component]string{Amnezia: "amnezia", Masque: "masque", Shoes: "shoes", Hysteria: "hysteria", HysteriaCascade: "hysteria"}[c]
		if name != "" && !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	for _, entry := range p.Components {
		add(entry.Installed.Component)
		if entry.Installed.Component == Cascade {
			for _, c := range p.Inventory.Components {
				if c.Component == Amnezia || c.Component == Masque {
					add(c.Component)
				}
			}
		}
	}
	return names
}

func (s *Service) VerifyUpdatedPaths(ctx context.Context, node util.UUID, p Plan) error {
	components := updatedVPNComponents(p)
	cascade := slices.ContainsFunc(p.Components, func(c PlannedComponent) bool {
		return c.Installed.Component == Cascade || c.Installed.Component == HysteriaCascade
	})
	before := slices.Clone(p.NetworkPaths)
	if p.Firewall != nil && len(p.Firewall.Entries) > 0 {
		before = slices.Clone(p.Firewall.Entries)
	}
	if cascade {
		for _, entry := range before {
			if entry.Direction == firewall.Routed && entry.Output == "lz-awg-out" && entry.Component != "" && !slices.Contains(components, entry.Component) {
				components = append(components, entry.Component)
			}
		}
		before = slices.DeleteFunc(before, func(p firewall.PlanEntry) bool {
			return p.Output == "lz-awg-out" || p.Reason == "Installed Hysteria 2 cascade exit"
		})
	}
	if len(components) == 0 {
		return nil
	}
	if p.Firewall == nil && p.Inventory.UFWMode != firewall.UFWActive {
		// The firewall can become active after admission. Older plans have no
		// baseline for this transition, so verify all current target paths.
		status, err := s.Run(provisioning.ObservationContext(ctx), node, firewall.InspectUFW)
		if err != nil {
			return err
		}
		switch strings.TrimSpace(status) {
		case "UFW: inactive", "UFW: absent":
			return nil
		case "UFW: active":
		default:
			return fmt.Errorf("cannot verify current UFW state")
		}
	}
	if s.Store == nil {
		return fmt.Errorf("missing target host for external path verification")
	}
	instance, err := s.Store.GetActiveNodeInstance(node)
	if err != nil {
		return err
	}
	return provisioning.VerifyTargetPaths(ctx, func(ctx context.Context, script string) (string, error) { return s.Run(ctx, node, script) }, components, instance.Host, before)
}
