package cascade

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"laz/internal/common/util"
	awgSettings "laz/internal/server/agent/amnezia/settings"
	domain "laz/internal/server/agent/common/cascade"
	hySettings "laz/internal/server/agent/hysteria/settings"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/provisioning/uninstall"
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
	previous := p.Related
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
		// Shoes renders the active link in the primary YAML update. Re-dispatching
		// the stored entry here would overwrite that new configuration.
		if entryChanged && p.Shoes != nil {
			continue
		}
		tunnel, routing := false, entryChanged
		if link.ExitNodeID == p.NodeID {
			if a, b := p.Shoes, p.PreviousShoes; a != nil && b != nil {
				tunnel = a.EndpointHost != b.EndpointHost || a.EndpointPort != b.EndpointPort || a.ObfsEnabled != b.ObfsEnabled || a.ObfsPassword != b.ObfsPassword || a.SettingsJSON != b.SettingsJSON
			}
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
		v.Hysteria = source.Type == model.NodeTypeNativeShoes || source.Type == model.NodeTypeNativeHy2
		raw, e := json.Marshal(v)
		if e != nil {
			return e
		}
		job := operations.CascadeUpdate{Shoes: source.Type == model.NodeTypeNativeShoes, OperationID: p.RecoveryID().Derive("cascade:" + link.ID.String()), SettingsRecovery: p.RecoveryID(), NodeID: source.ID, Initiator: p.Initiator, Reapply: true, UpdateTunnel: tunnel, UpdateRouting: routing, Plan: domain.Plan{Link: link, Membership: selected}, Previous: &selected, Snapshot: raw, DeadlineMS: time.Now().Add(operations.SettingsStepLifetime).UnixMilli()}
		if link.ExitNodeID == p.NodeID {
			job.ExitHysteria = p.Hysteria
			if job.Shoes {
				job.ExitHysteria = p.Shoes
			}
			job.ExitAmnezia = p.Amnezia
		}
		if e = s.planDelivery(&job, v); e != nil {
			return e
		}
		if _, e = s.run(ctx, source.ID, backupScript(job, v.Hysteria)); e != nil {
			return fmt.Errorf("%s: %w", source.Name, e)
		}
		for _, old := range previous {
			if old.Plan.Link.ID == job.Plan.Link.ID {
				job.ExtendTunnelBackup = old.ExtendTunnelBackup || job.UpdateTunnel && !old.UpdateTunnel
				job.ExtendRoutingBackup = old.ExtendRoutingBackup || job.UpdateRouting && !old.UpdateRouting
				job.UpdateTunnel = job.UpdateTunnel || old.UpdateTunnel
				job.UpdateRouting = job.UpdateRouting || old.UpdateRouting
				if e = s.ExtendBackup(ctx, job); e != nil {
					return e
				}
			}
		}
		p.Related = append(p.Related, job)
	}
	for _, old := range previous {
		found := false
		for _, job := range p.Related {
			if job.Plan.Link.ID == old.Plan.Link.ID {
				found = true
				break
			}
		}
		if !found {
			if err = s.ExtendBackup(ctx, old); err != nil {
				return err
			}
			p.Related = append(p.Related, old)
		}
	}
	return nil
}

func jobComponent(job operations.CascadeUpdate, hy bool) uninstall.Component {
	if job.Shoes {
		return uninstall.Shoes
	}
	return recoveryComponent(hy)
}
func recoveryComponent(hysteria bool) uninstall.Component {
	if hysteria {
		return uninstall.Hysteria
	}
	return uninstall.Cascade
}

func cascadeSettingsCommand(job operations.CascadeUpdate, action string, hysteria bool) string {
	path, _ := uninstall.ProcedureVersion.Path(jobComponent(job, hysteria))
	return "/bin/sh " + util.ShellQuote(path) + " cascade-settings-" + action + " " + job.OperationID.String()
}

func (s *Service) RelatedSettingsRecovery(ctx context.Context, p operations.SettingsUpdate, action string) error {
	var failures []error
	for _, job := range p.Related {
		if job.SettingsRecovery.IsZero() {
			continue
		}
		v, err := decode(job)
		if err != nil {
			return err
		}
		if action != "forget" {
			phase, err := s.runCascadeSettingsRecovery(ctx, job, v.Hysteria, action)
			if err == nil && !recoveryPhaseOK(action, phase, false) {
				err = fmt.Errorf("%w: каскад %s (%s)", operations.ErrSettingsRecoveryExpired, job.NodeID, phase)
			}
			if err != nil {
				failures = append(failures, err)
				if action != "abort" {
					break
				}
			}
		}
		if v.Hysteria || !job.UpdateRouting || action == "arm" {
			continue
		}
		for _, node := range v.Sources {
			if node == p.NodeID {
				continue
			}
			source, err := s.Store.GetNode(node)
			if err != nil {
				failures = append(failures, err)
				continue
			}
			component, enrolled := settingsRoutingComponent(job, source.Type)
			if !enrolled {
				continue
			}
			phase, err := provisioning.RunVPNSettingsRecovery(ctx, s.Store, component, node, job.SettingsRecovery, action)
			if err == nil && !recoveryPhaseOK(action, phase, true) {
				err = operations.ErrSettingsRecoveryExpired
			}
			if err != nil {
				failures = append(failures, err)
			}
		}
	}
	return errors.Join(failures...)
}

func (s *Service) runCascadeSettingsRecovery(ctx context.Context, job operations.CascadeUpdate, hysteria bool, action string) (string, error) {
	command := cascadeSettingsCommand(job, action, hysteria)
	if action == "arm" {
		restore := base64.StdEncoding.EncodeToString([]byte(restoreScript(job, hysteria)))
		prepare := uninstall.PrepareScript(jobComponent(job, hysteria))
		if !hysteria {
			prepare = "test -x /usr/local/bin/lazgate-cascade-utils\n" + prepare
		}
		command = prepare + "printf '%s' " + util.ShellQuote(restore) + " | base64 -d | " + command
	}
	raw, err := s.run(ctx, job.NodeID, "set -eu\n"+provisioning.SettingsGroupPrefix(ctx)+command+"\n")
	if err != nil {
		return "", err
	}
	return provisioning.ParseSettingsRecoveryPhase(raw)
}

func recoveryPhaseOK(action, phase string, optional bool) bool {
	if phase == "absent" && (optional || action == "abort") {
		return true
	}
	switch action {
	case "arm":
		return phase == "pending"
	case "check":
		return phase == "pending" || phase == "prepared" || phase == "committed"
	case "vote":
		return phase == "prepared" || phase == "committed"
	case "commit", "forget":
		return phase == "committed"
	case "abort":
		return phase == "rolled-back"
	}
	return false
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
		case operations.SettingsRoutingFirewall:
			if job.UpdateRouting {
				err = s.ApplyFirewall(ctx, job)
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
			if err == nil && job.SettingsRecovery.IsZero() {
				_, err = s.run(ctx, job.NodeID, restoreScript(job, v.Hysteria))
			}
			if err == nil {
				job.SettingsRecovery = util.UUID{}
				job.ExitAmnezia, job.ExitHysteria = nil, nil
				if job.UpdateTunnel {
					err = s.Verify(ctx, job)
				}
				if err == nil && job.UpdateRouting {
					err = s.verifyRouting(ctx, job, false)
				}
			}
		case operations.SettingsCascadeCleanup:
			_, err = s.run(ctx, job.NodeID, "set -eu\nrm -rf "+util.ShellQuote(backupDir(job))+"\n")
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

func (s *Service) ExtendBackup(ctx context.Context, p operations.CascadeUpdate) error {
	v, err := decode(p)
	if err != nil {
		return err
	}
	p.SettingsRecovery = util.UUID{}
	for _, item := range []struct{ needed, tunnel bool }{{p.ExtendTunnelBackup, true}, {p.ExtendRoutingBackup, false}} {
		if item.needed {
			if _, err = s.runOperation(ctx, p, extendedBackupScript(p, v.Hysteria, item.tunnel)); err != nil {
				return err
			}
		}
	}
	return nil
}
