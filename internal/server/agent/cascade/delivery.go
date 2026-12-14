package cascade

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

func (s *Service) discoverAvailable(ctx context.Context, id util.UUID) error {
	n, err := s.Store.GetNode(id)
	if err != nil {
		return err
	}
	if n.Status == model.StatusMaintenance {
		return nil
	}
	if n.Status == model.StatusDeleted {
		return errors.New("cascade server is deleted")
	}
	return s.discover(ctx, id)
}

// Plan delivery once, after reserving the participants. The logical owner stays
// NodeID; a shared host may be reached through its other, active VPN installation.
func (s *Service) planDelivery(p *operations.CascadeUpdate, v snapshot) error {
	p.ExecutionNodeID = util.UUID{}
	p.ActiveServices = nil
	for _, id := range v.Sources {
		n, err := s.Store.GetNode(id)
		if err != nil {
			return err
		}
		if n.Status == model.StatusMaintenance || n.Status == model.StatusDeleted {
			continue
		}
		if n.Status == model.StatusResuming {
			return errors.New("Дождитесь возвращения участников каскада в работу")
		}
		if p.ExecutionNodeID.IsZero() || id == p.NodeID {
			p.ExecutionNodeID = id
		}
		switch n.Type {
		case model.NodeTypeNativeAmneziaWG:
			p.ActiveServices = append(p.ActiveServices, "awg-quick@awg0")
		case model.NodeTypeNativeMasque:
			p.ActiveServices = append(p.ActiveServices, "laz-masque")
		}
	}
	p.Deferred = p.ExecutionNodeID.IsZero()
	n, err := s.Store.GetNode(p.Plan.Link.ExitNodeID)
	if err != nil {
		return err
	}
	p.ExitMaintenance = n.Status == model.StatusMaintenance
	return nil
}

func (s *Service) runOperation(ctx context.Context, p operations.CascadeUpdate, script string) (string, error) {
	if p.Deferred {
		return "", nil
	}
	id := p.ExecutionNodeID
	if id.IsZero() {
		id = p.NodeID
	}
	if !p.SettingsRecovery.IsZero() {
		v, err := decode(p)
		if err != nil {
			return "", err
		}
		script = "set -eu\nphase=$(" + cascadeSettingsCommand(p, "check", v.Hysteria) + ")\n" +
			"test \"$phase\" = 'LAZGATE_SETTINGS pending' || { echo 'Cascade settings recovery is no longer pending' >&2; exit 1; }\n" + script
	}
	return s.run(ctx, id, script)
}
