package updates

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
)

type Store interface {
	provisioning.NodeSSHStore
	ListNodes() []model.Node
	GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error)
	GetNodeRuntime(util.UUID) (model.NodeRuntime, error)
	GetHysteria2NodeConfig(util.UUID) (model.Hysteria2NodeConfig, error)
	GetAmneziaWGNodeConfig(util.UUID) (model.AmneziaWGNodeConfig, error)
}
type Service struct {
	Store           Store
	Source          Source
	ServerVersion   string
	RunRemote       func(context.Context, util.UUID, string) (string, error)
	ConfirmMasque   func(context.Context, util.UUID, util.UUID) error
	ConfirmHysteria func(context.Context, util.UUID, util.UUID) error
	ConfirmAmnezia  func(context.Context, util.UUID, util.UUID) error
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
	if node.IsZero() {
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
	inv, e := s.Inventory(ctx, node)
	if e != nil {
		return Plan{}, e
	}
	release, e := s.Source.Release(ctx, version)
	if e != nil {
		return Plan{}, e
	}
	plan, e := Prepare(inv, release, s.ServerVersion, node.IsZero())
	if e != nil {
		return plan, e
	}
	// Match physical installation UUIDs, not hostnames/IPs. Every observed agent
	// must be known, including agents reached through another SSH endpoint.
	owners := map[util.UUID]bool{}
	for _, c := range inv.Components {
		if c.Component != LazGate && c.Component != Cascade {
			owners[c.InstallationID] = false
		}
	}
	for _, n := range s.Store.ListNodes() {
		if n.Status == model.StatusDeleted {
			continue
		}
		a, e := s.installationForNode(n.ID)
		if e != nil {
			continue
		}
		if _, ok := owners[a.ID]; ok {
			if !node.IsZero() && n.Status != model.StatusActive {
				return plan, fmt.Errorf("node %s must leave maintenance before updating all components on its VPS", n.Name)
			}
			owners[a.ID] = true
			plan.NodeIDs = append(plan.NodeIDs, n.ID)
		}
		if node.IsZero() {
			runtime, e := s.Store.GetNodeRuntime(a.ID)
			if e != nil || !release.AgentCompatibility.Contains(runtime.AgentVersion) {
				return plan, fmt.Errorf("node %s: agent compatibility with the new LazGate is not confirmed", n.Name)
			}
		}
	}
	for id, found := range owners {
		if !found {
			return plan, fmt.Errorf("physical agent %s has no matching active node", id)
		}
	}
	return plan, nil
}

func (s *Service) Ready(ctx context.Context, p Plan, since time.Time) error {
	if len(p.Components) == 1 && p.Components[0].Installed.Component == LazGate {
		if n, e := Compare(s.ServerVersion, p.Components[0].Target.Version); e != nil || n != 0 {
			return errors.New("waiting for LazGate to start the expected version")
		}
		return nil
	}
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
		if n, e := Compare(runtime.AgentVersion, c.Target.Version); e != nil || n != 0 {
			return fmt.Errorf("waiting for %s version %s", c.Installed.Component, c.Target.Version)
		}
		matched := false
		for _, node := range p.NodeIDs {
			a, e := s.installationForNode(node)
			if e != nil || a.ID != c.Installed.InstallationID {
				continue
			}
			matched = true
			switch c.Installed.Component {
			case Masque:
				if s.ConfirmMasque == nil {
					return errors.New("MASQUE configuration confirmation unavailable")
				}
				if e := s.ConfirmMasque(ctx, node, p.ID); e != nil {
					return e
				}
			case Hysteria, Amnezia:
				confirm := s.ConfirmHysteria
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
	return nil
}
