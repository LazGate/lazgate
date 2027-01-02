package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

type Store interface {
	provisioning.NodeSSHStore
	ListNodesChecked() ([]model.Node, error)
	GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error)
	GetNodeRuntime(util.UUID) (model.NodeRuntime, error)
	GetHysteria2NodeConfig(util.UUID) (model.Hysteria2NodeConfig, error)
	GetAmneziaWGNodeConfig(util.UUID) (model.AmneziaWGNodeConfig, error)
}
type Service struct {
	AgentExchange     provisioning.AgentExchange
	ReleaseCompleted  chan struct{}
	catalogChecksOnce sync.Once
	catalogChecks     chan chan error
	panelMu           sync.Mutex
	runningRelease    string
	Catalog           CatalogStore
	Store             Store
	Source            Source
	ServerVersion     string
	RunRemote         func(context.Context, util.UUID, string) (string, error)
	ConfirmShoes      func(context.Context, util.UUID, util.UUID) error
	ConfirmMasque     func(context.Context, util.UUID, util.UUID) error
	ConfirmHysteria   func(context.Context, util.UUID, util.UUID) error
	ConfirmAmnezia    func(context.Context, util.UUID, util.UUID) error
}

func (s *Service) Run(ctx context.Context, node util.UUID, script string) (string, error) {
	if s.RunRemote != nil {
		return s.RunRemote(ctx, node, script)
	}
	if node.IsZero() {
		return "", errors.New("self update requires the local update service")
	}
	return provisioning.RunNodeScript(provisioning.DetachedControlContext(ctx), s.Store, node, script)
}
func (s *Service) installationForNode(node util.UUID) (model.AgentInstallation, error) {
	instance, err := s.Store.GetActiveNodeInstance(node)
	if err != nil {
		return model.AgentInstallation{}, err
	}
	return s.Store.GetActiveAgentInstallation(instance.ID)
}

func (s *Service) Inventory(ctx context.Context, node util.UUID) (Inventory, error) {
	var inv Inventory
	var raw string
	var e error
	if node.IsZero() && s.RunRemote == nil {
		raw, e = LocalCall(ctx, "inventory", nil, util.UUID{})
	} else {
		raw, e = s.Run(ctx, node, InventoryScript())
	}
	if e != nil {
		return inv, e
	}
	e = json.Unmarshal([]byte(raw), &inv)
	return inv, e
}
func (s *Service) Prepare(ctx context.Context, node util.UUID, version string) (Plan, error) {
	return s.PrepareFor(ctx, node, version, "")
}

func (s *Service) PrepareFor(ctx context.Context, node util.UUID, version, panel string) (Plan, error) {
	cat, err := s.SavedCatalog(ctx)
	if err != nil {
		return Plan{}, err
	}
	inv, err := s.Inventory(ctx, node)
	if err != nil {
		return Plan{}, err
	}
	current, err := installedRelease(inv, node.IsZero(), cat.Releases)
	if err != nil {
		return Plan{}, err
	}
	host, err := s.inspectHost(inv, node)
	if err != nil {
		return Plan{}, err
	}
	if !node.IsZero() && panel == "" {
		panel, err = s.installedPanel(ctx, cat)
		if err != nil {
			return Plan{}, err
		}
	}
	for _, release := range cat.Releases {
		if release.Version == version || strings.TrimPrefix(release.Version, "v") == strings.TrimPrefix(version, "v") {
			return host.plan(current, release, panel)
		}
	}
	return Plan{}, errors.New("release is absent from the saved catalog")
}

// A single VPS may use the selected panel release as its ceiling, but must
// already be compatible with the running panel before it can launch.
func (s *Service) PrepareSingle(ctx context.Context, node util.UUID, version, ceiling string) (Plan, error) {
	if ceiling == "" || node.IsZero() {
		return s.Prepare(ctx, node, version)
	}
	if _, err := s.Prepare(ctx, util.UUID{}, ceiling); err != nil {
		return Plan{}, err
	}
	plan, err := s.PrepareFor(ctx, node, version, ceiling)
	if err != nil {
		return Plan{}, err
	}
	actual, err := s.PanelVersion(ctx)
	if err != nil {
		return Plan{}, err
	}
	if !plan.Release.ServerCompatibility.Contains(actual) {
		return Plan{}, errors.New("update the panel before this server")
	}
	return plan, err
}

// A running panel retains its confirmed release until its process restarts.
func (s *Service) installedPanel(ctx context.Context, cat Catalog) (string, error) {
	s.panelMu.Lock()
	defer s.panelMu.Unlock()
	if s.runningRelease != "" {
		return s.runningRelease, nil
	}
	inv, err := s.Inventory(ctx, util.UUID{})
	if err != nil {
		return "", err
	}
	for _, c := range inv.Components {
		if c.Component != LazGate {
			continue
		}
		if n, e := Compare(c.Version, s.ServerVersion); e != nil || n != 0 {
			break
		}
		s.runningRelease, err = installedRelease(inv, true, cat.Releases)
		return s.runningRelease, err
	}
	return "", errors.New("running panel version does not match installed panel")
}
func (s *Service) PanelVersion(ctx context.Context) (string, error) {
	cat, err := s.SavedCatalog(ctx)
	if err != nil {
		return "", err
	}
	return s.installedPanel(ctx, cat)
}

type inspectedHost struct {
	inv           Inventory
	self          bool
	nodes         []util.UUID
	installations map[util.UUID]util.UUID
	agents        []model.NodeRuntime
}

func (h inspectedHost) plan(current string, release Release, panel string) (Plan, error) {
	newer := false
	for _, baseline := range strings.Split(current, ", ") {
		n, err := Compare(release.Version, baseline)
		if err != nil || n < 0 {
			return Plan{}, errors.New("release precedes an installed component release")
		}
		newer = newer || n > 0
	}
	if !newer {
		return Plan{}, errors.New("a newer release is required")
	}
	if !h.self && !supportsPanel(release, panel) {
		return Plan{}, errors.New("release requires a compatible panel version")
	}
	for _, agent := range h.agents {
		if !release.AgentCompatibility.Contains(agent.AgentVersion) {
			return Plan{}, errors.New("release is incompatible with a registered agent")
		}
	}
	p, err := Prepare(h.inv, release, panel, h.self)
	p.NodeIDs = h.nodes
	p.NodeInstallations = h.installations
	if err == nil && h.self {
		_, err = (LocalRequest{Action: "launch", Plan: &p, ID: p.ID}).encode()
	}
	return p, err
}
func (s *Service) inspectHost(inv Inventory, node util.UUID) (inspectedHost, error) {
	host := inspectedHost{inv: inv, self: node.IsZero()}
	if inv.HostID.IsZero() || inv.Fingerprint.IsZero() {
		return host, errors.New("incomplete host inventory")
	}
	if host.self {
		for _, c := range inv.Components {
			if c.Component == LazGate {
				if n, e := Compare(c.Version, s.ServerVersion); e != nil || n != 0 {
					return host, errors.New("running panel version does not match installed panel")
				}
			}
		}
	}
	// Match physical installation UUIDs, not hostnames/IPs. Every observed agent
	// must be known, including agents reached through another SSH endpoint.
	owners := map[util.UUID]bool{}
	for _, c := range inv.Components {
		if c.Component != LazGate && c.Component != Cascade {
			owners[c.InstallationID] = false
		}
	}
	nodes, err := s.Store.ListNodesChecked()
	if err != nil {
		return host, fmt.Errorf("cannot check registered servers: %w", err)
	}
	for _, n := range nodes {
		if n.Status == model.StatusDeleted {
			continue
		}
		a, e := s.installationForNode(n.ID)
		if errors.Is(e, storageerrors.ErrNotFound) {
			continue
		}
		if e != nil {
			return host, fmt.Errorf("node %s: cannot check agent installation: %w", n.Name, e)
		}
		if _, ok := owners[a.ID]; ok {
			if !node.IsZero() && n.Status != model.StatusActive {
				return host, fmt.Errorf("node %s must leave maintenance before updating all components on its VPS", n.Name)
			}
			owners[a.ID] = true
			host.nodes = append(host.nodes, n.ID)
			if !host.self {
				if host.installations == nil {
					host.installations = map[util.UUID]util.UUID{}
				}
				host.installations[n.ID] = a.ID
			}
		}
		if node.IsZero() {
			runtime, e := s.Store.GetNodeRuntime(a.ID)
			if _, ve := Version(runtime.AgentVersion); e != nil || ve != nil {
				return host, fmt.Errorf("node %s: agent compatibility with the new panel version is not confirmed", n.Name)
			}
			host.agents = append(host.agents, runtime)
		}
	}
	if !node.IsZero() && !slices.Contains(host.nodes, node) {
		return host, errors.New("inventory does not include the selected installation")
	}
	slices.SortFunc(host.nodes, func(a, b util.UUID) int { return strings.Compare(a.String(), b.String()) })
	for id, found := range owners {
		if !found {
			return host, fmt.Errorf("physical agent %s has no matching active node", id)
		}
	}
	return host, nil
}

func (s *Service) Ready(ctx context.Context, p Plan, since time.Time) error {
	return s.ReadyWithVersions(ctx, p, since, func(Installed, string) {})
}

// ReadyWithVersions reports fresh observations even when a later readiness
// check fails. The version and configuration acknowledgements are independent.
func (s *Service) ReadyWithVersions(ctx context.Context, p Plan, since time.Time, observed func(Installed, string)) error {
	if len(p.Components) == 1 && p.Components[0].Installed.Component == LazGate {
		observed(p.Components[0].Installed, s.ServerVersion)
		if n, e := Compare(s.ServerVersion, p.Components[0].Target.Version); e != nil || n != 0 {
			return errors.New("waiting for the panel to start the expected version")
		}
		return nil
	}
	confirmed := map[util.UUID]bool{}
	for _, c := range p.Components {
		if c.Installed.Component == Cascade || c.Installed.Component == HysteriaCascade {
			continue
		}
		runtime, e := s.Store.GetNodeRuntime(c.Installed.InstallationID)
		if e != nil {
			return e
		}
		if runtime.AgentStatus != "online" || runtime.LastHeartbeatAt.Before(since) || time.Since(runtime.LastHeartbeatAt) > model.NodeHeartbeatFreshness {
			return fmt.Errorf("waiting for agent %s to reconnect", c.Installed.Component)
		}
		observed(c.Installed, runtime.AgentVersion)
		if n, e := Compare(runtime.AgentVersion, c.Target.Version); e != nil || n != 0 {
			return fmt.Errorf("waiting for %s version %s", c.Installed.Component, c.Target.Version)
		}
		matched := false
		for _, node := range p.NodeIDs {
			a, e := s.installationForNode(node)
			if e != nil {
				return fmt.Errorf("node %s: cannot confirm agent installation: %w", node, e)
			}
			if expected, ok := p.NodeInstallations[node]; ok && a.ID != expected {
				return fmt.Errorf("node %s changed its reviewed agent installation", node)
			}
			if a.ID != c.Installed.InstallationID {
				continue
			}
			matched = true
			confirmed[node] = true
			switch c.Installed.Component {
			case Masque:
				if s.ConfirmMasque == nil {
					return errors.New("MASQUE configuration confirmation unavailable")
				}
				if e := s.ConfirmMasque(ctx, node, p.ID); e != nil {
					return e
				}
			case Hysteria, Amnezia, Shoes:
				confirm := s.ConfirmHysteria
				if c.Installed.Component == Shoes {
					confirm = s.ConfirmShoes
				}
				if c.Installed.Component == Amnezia {
					confirm = s.ConfirmAmnezia
				}
				if confirm == nil {
					return fmt.Errorf("%s live configuration confirmation unavailable", c.Installed.Component)
				}
				if e := confirm(ctx, node, p.ID); e != nil {
					return e
				}

			}
		}
		if !matched {
			return errors.New("updated agent has no matching node for live configuration confirmation")
		}
	}
	for _, node := range p.NodeIDs {
		if !confirmed[node] {
			return fmt.Errorf("node %s no longer belongs to a reviewed agent installation", node)
		}
	}
	return nil
}
