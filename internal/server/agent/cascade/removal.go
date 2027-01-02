package cascade

import (
	"context"
	"errors"
	"laz/internal/common/util"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/common/model"
)

type removalStore interface {
	domain.Store
	GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error)
	GetUser(util.UUID) (model.User, error)
	FinishVPNRemoval(context.Context, util.UUID, util.UUID, domain.Removal) error
}

// Recheck the plan under the operation reservations, including on retries.
func (s *Service) CheckRemoval(ctx context.Context, node, installation util.UUID, plan domain.Removal) error {
	st, ok := s.Store.(removalStore)
	if !ok {
		return errors.New("VPN removal unavailable")
	}
	n, err := s.Store.GetNode(node)
	if err != nil {
		return err
	}
	if n.Status == model.StatusDeleted {
		return nil
	}
	i, err := s.Store.GetActiveNodeInstance(node)
	if err != nil {
		return err
	}
	a, err := st.GetActiveAgentInstallation(i.ID)
	if err != nil {
		return err
	}
	if a.ID != installation {
		return errors.New("Установка VPN изменилась. Обновите страницу сервера.")
	}
	state, err := st.CascadeState(ctx)
	if err != nil {
		return err
	}
	current, err := state.PlanRemoval(node)
	if err != nil {
		return err
	}
	if plan != current {
		return errors.New("Каскад изменился. Обновите страницу сервера.")
	}
	if plan.Last {
		c, e := s.Store.GetConnection(plan.Link.ConnectionID)
		if e != nil {
			return e
		}
		u, e := st.GetUser(plan.Link.UserID)
		if e != nil {
			return e
		}
		if !u.System || c.UserID != u.ID || c.NodeID != plan.Link.ExitNodeID {
			return errors.New("invalid cascade credential")
		}
	}
	return nil
}

// The host uninstaller already detached local routing. Never run a second SSH
// detach against a machine whose management account has just been removed.
func (s *Service) FinishRemoval(ctx context.Context, node, installation util.UUID, plan domain.Removal) error {
	if err := s.CheckRemoval(ctx, node, installation, plan); err != nil {
		return err
	}
	n, err := s.Store.GetNode(node)
	if err != nil || n.Status == model.StatusDeleted {
		return err
	}
	if plan.Last {
		if err := s.revoke(ctx, plan.Link.ConnectionID); err != nil {
			return err
		}
	}
	return s.Store.(removalStore).FinishVPNRemoval(ctx, node, installation, plan)
}
