package shoes

import (
	"context"
	"encoding/json"
	"errors"

	"laz/internal/common/protocol/shoes/config"
	"laz/internal/common/util"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

// Resolve credentials just before dispatch. The ordinary settings snapshot
// never contains a second copy of the technical connection's password.
func (s SettingsOperation) tunnel(ctx context.Context, node util.UUID, job *operations.CascadeUpdate) ([]byte, error) {
	if job != nil && job.Detach {
		return nil, nil
	}
	st, ok := s.Store.(interface {
		CascadeState(context.Context) (domain.State, error)
		GetHysteria2ConnectionMaterial(util.UUID) (model.Hysteria2ConnectionMaterial, error)
	})
	if !ok {
		return nil, errors.New("cascade storage unavailable")
	}
	var plan domain.Plan
	if job == nil {
		state, err := st.CascadeState(ctx)
		if err != nil {
			return nil, err
		}
		for _, member := range state.Memberships {
			if member.NodeID != node {
				continue
			}
			if !plan.Membership.NodeID.IsZero() {
				return nil, errors.New("duplicate Shoes cascade")
			}
			plan.Membership = member
			for _, link := range state.Links {
				if member.LinkID == link.ID {
					plan.Link = link
					break
				}
			}
		}
		if plan.Membership.NodeID.IsZero() {
			return nil, nil
		}
	} else {
		plan = job.Plan
	}
	if plan.Link.ConnectionID.IsZero() || plan.Membership.NodeID != node {
		return nil, errors.New("missing Shoes cascade link")
	}
	exit, err := s.Store.GetNode(plan.Link.ExitNodeID)
	if err != nil {
		return nil, err
	}
	if exit.Type != model.NodeTypeNativeShoes || exit.Status == model.StatusDeleted {
		return nil, errors.New("invalid Shoes exit")
	}
	c, err := s.Store.GetHysteria2NodeConfig(exit.ID)
	if err != nil {
		return nil, err
	}
	if job != nil && job.ExitHysteria != nil {
		c = *job.ExitHysteria
	}
	if c.NodeID != exit.ID || c.EndpointPort < 1 || c.EndpointPort > 65535 {
		return nil, errors.New("invalid exit settings")
	}
	opts, err := config.Decode([]byte(c.SettingsJSON))
	if err != nil {
		return nil, err
	}
	material, err := st.GetHysteria2ConnectionMaterial(plan.Link.ConnectionID)
	if err != nil {
		return nil, err
	}
	if material.ConnectionID != plan.Link.ConnectionID || material.Password == "" {
		return nil, errors.New("missing Shoes transit credential")
	}
	t := config.Tunnel{Host: c.EndpointHost, Port: uint16(c.EndpointPort), ID: material.ConnectionID, Password: material.Password, UDP: opts.UDP, Policy: plan.Membership.Policy}
	if c.ObfsEnabled {
		if c.ObfsType != "salamander" || len(c.ObfsPassword) < 4 {
			return nil, errors.New("invalid exit obfuscation")
		}
		t.Salamander = c.ObfsPassword
	}
	return json.Marshal(t)
}

func (s SettingsOperation) ApplyCascade(ctx context.Context, job operations.CascadeUpdate) error {
	c, err := s.Store.GetHysteria2NodeConfig(job.NodeID)
	if err != nil {
		return err
	}
	reason, err := s.dispatch(ctx, util.New(), operations.SettingsUpdate{NodeID: job.NodeID, OperationID: job.OperationID, Shoes: &c}, &c, &job)
	if err != nil {
		return err
	}
	if reason != "" {
		return errors.New(reason)
	}
	return nil
}
