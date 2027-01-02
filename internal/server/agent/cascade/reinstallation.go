package cascade

import (
	"context"
	"encoding/json"
	"laz/internal/common/util"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"time"
)

// ReinstallationPlans pins the existing memberships and credentials. It neither
// detaches the node in LazGate nor rotates a neighbour's connection material.
func (s *Service) ReinstallationPlans(ctx context.Context, node, id util.UUID) ([]operations.CascadeUpdate, error) {
	st, err := s.stateStore()
	if err != nil {
		return nil, err
	}
	state, err := st.CascadeState(ctx)
	if err != nil {
		return nil, err
	}
	var plans []operations.CascadeUpdate
	for _, link := range state.Links {
		var selected domain.Membership
		var source model.Node
		v := snapshot{State: state, PreviousLink: &link}
		involved := link.ExitNodeID == node
		for _, membership := range state.Memberships {
			if membership.LinkID != link.ID {
				continue
			}
			v.Sources = append(v.Sources, membership.NodeID)
			if membership.NodeID == node {
				involved = true
			}
			n, e := s.Store.GetNode(membership.NodeID)
			if e != nil {
				return nil, e
			}
			if n.Status == model.StatusActive && (source.ID.IsZero() || n.ID == node) {
				selected, source = membership, n
			}
		}
		if !involved || source.ID.IsZero() {
			continue
		}
		v.Hysteria = source.Type == model.NodeTypeNativeShoes || source.Type == model.NodeTypeNativeHy2
		raw, e := json.Marshal(v)
		if e != nil {
			return nil, e
		}
		p := operations.CascadeUpdate{Shoes: source.Type == model.NodeTypeNativeShoes, OperationID: id.Derive("reinstall:" + link.ID.String()), NodeID: source.ID, ExecutionNodeID: source.ID, Reapply: true, UpdateTunnel: true, UpdateRouting: true, Plan: domain.Plan{Link: link, Membership: selected}, Previous: &selected, Snapshot: raw, DeadlineMS: time.Now().Add(operations.SettingsStepLifetime).UnixMilli()}
		if err = s.planDelivery(&p, v); err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return plans, nil
}

func (s *Service) PrepareReinstallation(ctx context.Context, p *operations.CascadeUpdate) error {
	if !p.ReplacesOperationID.IsZero() && !p.Deferred {
		stoppedCtx := provisioning.WithStages(ctx, p.ReplacesOperationID, util.UUID{})
		running, err := provisioning.CancelStages(stoppedCtx, func(ctx context.Context, script string) (string, error) { return s.runOperation(ctx, *p, script) }, true)
		if err != nil {
			return err
		}
		if running {
			return provisioning.WaitForStage(ctx, "Waiting for previous cascade executor to stop")
		}
	}

	if err := s.Prepare(ctx, p); err != nil {
		return err
	}
	st, err := s.stateStore()
	if err != nil {
		return err
	}
	state, err := st.CascadeState(ctx)
	if err != nil {
		return err
	}
	p.ExtendTunnelBackup = p.ExtendTunnelBackup || !p.UpdateTunnel
	p.ExtendRoutingBackup = p.ExtendRoutingBackup || !p.UpdateRouting
	if err = s.ExtendBackup(ctx, *p); err != nil {
		return err
	}
	p.UpdateTunnel, p.UpdateRouting = true, true
	p.RemoveLink = true
	for _, member := range state.Memberships {
		if member.LinkID == p.Plan.Link.ID && member.NodeID != p.NodeID {
			p.RemoveLink = false
		}
	}
	return nil
}

func (s *Service) CancelStages(ctx context.Context, p operations.CascadeUpdate) (bool, error) {
	if p.Deferred {
		return false, nil
	}
	return provisioning.CancelStages(ctx, func(ctx context.Context, script string) (string, error) { return s.runOperation(ctx, p, script) })
}
