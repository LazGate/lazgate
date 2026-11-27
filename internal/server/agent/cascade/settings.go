package cascade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	awgSettings "laz/internal/server/agent/amnezia/settings"
	domain "laz/internal/server/agent/common/cascade"
	hySettings "laz/internal/server/agent/hysteria/settings"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
)

// PrepareSettings freezes one restoration snapshot per outgoing link. A shared
// Amnezia/MASQUE host is updated once, even when both entries use that link.
func (s *Service) PrepareSettings(ctx context.Context, p *operations.SettingsUpdate) error {
	st, err := s.stateStore()
	if err != nil {
		return err
	}
	state, err := st.CascadeState(ctx)
	if err != nil {
		return err
	}
	p.Related = nil
	for _, link := range state.Links {
		var members []domain.Membership
		entryChanged := false
		for _, m := range state.Memberships {
			if m.LinkID == link.ID {
				members = append(members, m)
				entryChanged = entryChanged || m.NodeID == p.NodeID
			}
		}
		if !entryChanged && link.ExitNodeID != p.NodeID {
			continue
		}
		tunnel, routing := false, entryChanged
		if link.ExitNodeID == p.NodeID {
			if p.Hysteria != nil && p.PreviousHysteria != nil {
				material, e := s.Store.GetHysteria2ConnectionMaterial(link.ConnectionID)
				if e != nil {
					return e
				}
				before, e := hySettings.CascadeClient(*p.PreviousHysteria, link.ConnectionID, material)
				if e != nil {
					return e
				}
				after, e := hySettings.CascadeClient(*p.Hysteria, link.ConnectionID, material)
				if e != nil {
					return e
				}
				tunnel = before != after
			}
			if p.Amnezia != nil && p.PreviousAmnezia != nil {
				material, e := s.Store.GetAmneziaWGConnectionMaterial(link.ConnectionID)
				if e != nil {
					return e
				}
				before, e := awgSettings.CascadeClient(*p.PreviousAmnezia, material)
				if e != nil {
					return e
				}
				after, e := awgSettings.CascadeClient(*p.Amnezia, material)
				if e != nil {
					return e
				}
				tunnel = before != after
				routing = routing || p.Amnezia.OutgoingIPv6 != p.PreviousAmnezia.OutgoingIPv6
			}
		}
		if !tunnel && !routing {
			continue
		}
		var source model.Node
		var selected domain.Membership
		v := snapshot{State: state, PreviousLink: &link}
		for _, m := range members {
			n, e := s.Store.GetNode(m.NodeID)
			if e != nil {
				return e
			}
			v.Sources = append(v.Sources, m.NodeID)
			if n.Status != model.StatusMaintenance && n.Status != model.StatusDeleted && (source.ID.IsZero() || m.NodeID == p.NodeID) {
				source = n
				selected = m
			}
		}
		if source.ID.IsZero() {
			continue
		}
		v.Hysteria = source.Type == model.NodeTypeNativeHy2
		raw, e := json.Marshal(v)
		if e != nil {
			return e
		}
		job := operations.CascadeUpdate{OperationID: p.OperationID.Derive("cascade:" + link.ID.String()), NodeID: source.ID, Initiator: p.Initiator, Reapply: true, UpdateTunnel: tunnel, UpdateRouting: routing, Plan: domain.Plan{Link: link, Membership: selected}, Previous: &selected, Snapshot: raw, DeadlineMS: time.Now().Add(operations.SettingsStepLifetime).UnixMilli()}
		if link.ExitNodeID == p.NodeID {
			job.ExitHysteria = p.Hysteria
			job.ExitAmnezia = p.Amnezia
		}
		if e = s.planDelivery(&job, v); e != nil {
			return e
		}
		if _, e = s.run(ctx, source.ID, backupScript(job, v.Hysteria)); e != nil {
			return fmt.Errorf("%s: %w", source.Name, e)
		}
		p.Related = append(p.Related, job)
	}
	return nil
}

// RelatedSettings never publishes or rotates credentials: these jobs belong to
// the parent settings transaction, whose publication happens after all checks.
func (s *Service) RelatedSettings(ctx context.Context, p operations.SettingsUpdate, step string) error {
	jobs := p.Related
	var failures []error
	for i := range jobs {
		j := i
		if step == operations.SettingsRollback {
			j = len(jobs) - 1 - i
		}
		job := jobs[j]
		var err error
		switch step {
		case operations.SettingsTunnelApply:
			if job.UpdateTunnel {
				err = s.ApplyTunnel(ctx, job)
			}
		case operations.SettingsTunnelVerify:
			if job.UpdateTunnel {
				err = s.Verify(ctx, job)
			}
		case operations.SettingsRoutingApply:
			if job.UpdateRouting {
				err = s.ApplyRouting(ctx, job)
			}
		case operations.SettingsRoutingVerify:
			if job.UpdateRouting {
				err = s.VerifyRouting(ctx, job)
			}
		case operations.SettingsRollback:
			var v snapshot
			v, err = decode(job)
			if err == nil {
				_, err = s.run(ctx, job.NodeID, restoreScript(job, v.Hysteria))
			}
			if err == nil {
				job.ExitAmnezia, job.ExitHysteria = nil, nil
				if job.UpdateTunnel {
					err = s.Verify(ctx, job)
				}
				if err == nil && job.UpdateRouting {
					err = s.VerifyRouting(ctx, job)
				}
			}
		case operations.SettingsCascadeCleanup:
			_, err = s.run(ctx, job.NodeID, "set -eu\nrm -rf "+provisioning.ShellQuote(backupDir(job))+"\n")
		}
		if err != nil {
			name := job.NodeID.String()
			if n, e := s.Store.GetNode(job.NodeID); e == nil {
				name = n.Name
			}
			failure := fmt.Errorf("%s: %w", name, err)
			if step != operations.SettingsRollback {
				return failure
			}
			failures = append(failures, failure)
		}
	}
	return errors.Join(failures...)
}
