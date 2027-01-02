package web

import (
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	adminauth "laz/internal/server/admin"
	"laz/internal/server/agent/amnezia"
	"laz/internal/server/agent/hysteria"
	"laz/internal/server/agent/masque"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/shoes"
	auditsvc "laz/internal/server/common/audit"
	httpx "laz/internal/server/common/web"
	"net/http"
	"strings"
)

func installationCleanupMessage(id, initiator util.UUID, kind string, saved queue.Message) (util.UUID, queue.Message, error) {
	if strings.HasPrefix(saved.Type, "reinstall.") {
		var p operations.Reinstallation
		if err := json.Unmarshal(saved.Payload, &p); err != nil {
			return util.UUID{}, queue.Message{}, err
		}
		target := p.Target
		target.Instance.Host, target.Instance.SSHPort = p.Access.Host, p.Access.Port
		target.Instance.SSHUser, target.Instance.SSHKey, target.Password = p.Access.User, p.Access.PrivateKey, p.Access.Password
		state, err := hysteria.PrepareInstallationCleanup(target)
		if err != nil {
			return util.UUID{}, queue.Message{}, err
		}
		state.CleanupLineage = []provisioning.ReinstallationOwner{{OperationID: p.OperationID, ReplacementID: p.ReplacementID}}
		if p.Restart != nil {
			state.CleanupLineage = append(state.CleanupLineage, provisioning.ReinstallationOwner{OperationID: p.Restart.OperationID, ReplacementID: p.Restart.ReplacementID})
			state.CleanupLineage = append(state.CleanupLineage, p.Restart.Ancestors...)
		}
		state.EventPrincipal = initiator
		return state.NodeID, hysteria.NewHysteriaUninstallMessage(id, state), nil
	}
	seed, access, err := operations.InstallationCleanupSeed(saved, kind)
	if err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	var target operations.InstallationCleanupTarget
	switch kind {
	case "hysteria2.install":
		target, err = hysteria.InstallationCleanupTarget(seed)
	case "amneziawg.install":
		target, err = amnezia.InstallationCleanupTarget(seed)
	case "shoes.install":
		target, err = shoes.InstallationCleanupTarget(seed)
	case "masque.install":
		target, err = masque.InstallationCleanupTarget(seed)
	default:
		err = errors.New("unsupported VPN installation")
	}
	if err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	if access != nil {
		// Before bootstrap completes, the management account may not exist yet.
		// Use only the original saved access, never credentials supplied by this request.
		if access.Host != target.Instance.Host || access.Port != target.Instance.SSHPort {
			return util.UUID{}, queue.Message{}, errors.New("saved bootstrap host mismatch")
		}
		target.Instance.SSHUser = access.User
		target.Instance.SSHKey = access.PrivateKey
		target.Password = access.Password
	}
	state, err := hysteria.PrepareInstallationCleanup(target)
	if err != nil {
		return util.UUID{}, queue.Message{}, err
	}
	state.EventPrincipal = initiator
	return state.NodeID, hysteria.NewHysteriaUninstallMessage(id, state), nil
}

func (a *App) cleanupInstallation(w http.ResponseWriter, r *http.Request) {
	principal, ok := adminauth.Authorize(r.Context(), adminauth.PermissionNodesWrite)
	if !ok {
		httpx.Error(w, http.StatusForbidden, "permission denied")
		return
	}
	source, ok := httpx.ParseUUID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	control, ok := a.operations.(operations.InstallationCleanupControl)
	if !ok {
		httpx.Error(w, http.StatusServiceUnavailable, "Installation cleanup is unavailable")
		return
	}
	id := util.New()
	err := control.StartInstallationCleanup(r.Context(), source, id, principal.IdentityID, func(kind string, m queue.Message) (util.UUID, queue.Message, error) {
		return installationCleanupMessage(id, principal.IdentityID, kind, m)
	})
	if err != nil {
		httpx.Error(w, http.StatusConflict, err.Error())
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "nodes.vpn.cleanup", EntityType: "node_operation", EntityID: source, Details: map[string]any{"operation_id": id, "source_operation_id": source}})
	httpx.JSON(w, http.StatusAccepted, map[string]any{"operation_id": id})
}
