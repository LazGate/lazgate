package web

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	adminauth "laz/internal/server/admin"
	"laz/internal/server/agent/amnezia"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/hysteria"
	"laz/internal/server/agent/masque"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/shoes"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	httpx "laz/internal/server/common/web"
	"net/http"
)

func reinstallationMessage(id, initiator util.UUID, kind string, saved queue.Message) (util.UUID, queue.Message, error) {
	seed, bootstrap, err := operations.InstallationCleanupSeed(saved, kind)
	if err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	var target operations.InstallationCleanupTarget
	var next queue.Message
	var replacement util.UUID
	switch kind {
	case "hysteria2.install":
		target, err = hysteria.InstallationCleanupTarget(seed)
		if err == nil {
			replacement, next, err = hysteria.ReinstallationSeed(id, initiator, seed)
		}
	case "amneziawg.install":
		target, err = amnezia.InstallationCleanupTarget(seed)
		if err == nil {
			replacement, next, err = amnezia.ReinstallationSeed(id, initiator, seed)
		}
	case "shoes.install":
		target, err = shoes.InstallationCleanupTarget(seed)
		if err == nil {
			replacement, next, err = shoes.ReinstallationSeed(id, initiator, seed)
		}
	case "masque.install":
		target, err = masque.InstallationCleanupTarget(seed)
		if err == nil {
			replacement, next, err = masque.ReinstallationSeed(id, initiator, seed)
		}
	default:
		err = errors.New("unsupported reinstallation protocol")
	}
	if err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	if _, err = hysteria.PrepareInstallationCleanup(target); err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	access := provisioning.SSHConfig{Host: target.Instance.Host, Port: target.Instance.SSHPort, User: target.Instance.SSHUser, PrivateKey: target.Instance.SSHKey}
	if bootstrap != nil {
		access = *bootstrap
	}
	p := operations.Reinstallation{OperationID: id, NodeID: target.Node.ID, Kind: kind, Target: target, Access: access, ReplacementID: replacement, Inner: next}
	return target.Node.ID, p.Message(operations.ReinstallAccess), nil
}

func (a *App) reinstallOperation(w http.ResponseWriter, r *http.Request) {
	principal, ok := adminauth.Authorize(r.Context(), adminauth.PermissionNodesWrite)
	if !ok {
		httpx.Error(w, 403, "permission denied")
		return
	}
	source, ok := httpx.ParseUUID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	op, e := a.operations.GetOperation(r.Context(), source)
	if e != nil {
		httpx.StoreError(w, e)
		return
	}
	if op.Kind == "cascade.update" || op.Kind == "cascade.reinstall" {
		control, ok := a.operations.(interface {
			StartCascadeReinstallation(context.Context, util.UUID, util.UUID, util.UUID) error
		})
		if !ok {
			httpx.Error(w, 503, "Cascade reinstallation unavailable")
			return
		}
		id := util.New()
		if err := control.StartCascadeReinstallation(r.Context(), source, id, principal.IdentityID); err != nil {
			httpx.Error(w, 409, err.Error())
			return
		}
		a.recordAudit(r, auditsvc.Event{Action: "nodes.cascade.reinstall", EntityType: "node_operation", EntityID: source, Details: map[string]any{"operation_id": id}})
		httpx.JSON(w, 202, map[string]any{"operation_id": id})
		return
	}
	// Serialize admission with entering/leaving maintenance. Reject before the
	// transport transaction can reserve a host or invalidate the source operation.
	if a.lifecycle != nil {
		a.lifecycle.Mu.Lock()
		defer a.lifecycle.Mu.Unlock()
	}
	node, err := a.store.GetNode(op.NodeID)
	if err != nil && !errors.Is(err, storageerrors.ErrNotFound) {
		httpx.StoreError(w, err)
		return
	}
	if err == nil && node.Status != model.StatusActive {
		httpx.Error(w, 409, "Переустановка доступна только для активного сервера. Сначала верните сервер из обслуживания")
		return
	}
	control, ok := a.operations.(interface {
		StartReinstallation(context.Context, util.UUID, util.UUID, util.UUID, operations.InstallationCleanupBuilder) error
	})
	if !ok {
		httpx.Error(w, 503, "Reinstallation unavailable")
		return
	}
	id := util.New()
	err = control.StartReinstallation(r.Context(), source, id, principal.IdentityID, func(kind string, m queue.Message) (util.UUID, queue.Message, error) {
		updated, err := operations.EditInstallationSeed(m, func(seed json.RawMessage) (json.RawMessage, error) {
			switch kind {
			case "hysteria2.install":
				return a.nodeInstall.RefreshInstallationSeed(seed)
			case "amneziawg.install":
				return a.awgInstall.RefreshInstallationSeed(seed)
			case "masque.install":
				return a.masqueInstall.RefreshInstallationSeed(seed)
			case "shoes.install":
				return a.shoesInstall.RefreshInstallationSeed(seed)
			}
			return nil, errors.New("unsupported installation")
		})
		if err != nil {
			return util.UUID{}, queue.Message{}, err
		}
		node, message, err := reinstallationMessage(id, principal.IdentityID, kind, updated)
		if err != nil {
			return node, message, err
		}
		var prepared operations.Reinstallation
		if err = json.Unmarshal(message.Payload, &prepared); err != nil {
			return node, message, err
		}
		if active, ok := a.store.(interface {
			GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error)
		}); ok {
			agent, e := active.GetActiveAgentInstallation(prepared.Target.Instance.ID)
			if e != nil && !errors.Is(e, storageerrors.ErrNotFound) {
				return node, message, e
			}
			if e == nil {
				prepared.Inner, err = operations.EditInstallationSeed(prepared.Inner, func(seed json.RawMessage) (json.RawMessage, error) {
					var data map[string]json.RawMessage
					if e := json.Unmarshal(seed, &data); e != nil {
						return nil, e
					}
					data["replaces"], _ = json.Marshal(agent.ID)
					return json.Marshal(data)
				})
				if err != nil {
					return node, message, err
				}
				message = prepared.Message(operations.ReinstallAccess)
			}
		}
		if topology, ok := a.store.(domain.Store); ok {
			state, e := topology.CascadeState(r.Context())
			if e != nil {
				return node, message, e
			}
			var p operations.Reinstallation
			if e = json.Unmarshal(message.Payload, &p); e != nil {
				return node, message, e
			}
			p.Related = state.RelatedNodes(node)
			message = p.Message(operations.ReinstallAccess)
		}
		return node, message, nil
	})
	if err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "nodes.vpn.reinstall", EntityType: "node_operation", EntityID: source, Details: map[string]any{"operation_id": id}})
	httpx.JSON(w, 202, map[string]any{"operation_id": id})
}
