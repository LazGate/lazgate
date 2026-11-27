package web

import (
	"laz/internal/common/util"
	admin "laz/internal/server/admin"
	"laz/internal/server/common/audit"
	httpx "laz/internal/server/common/web"
	"net/http"
)

func (a *App) nodeLifecycle(w http.ResponseWriter, r *http.Request, id util.UUID, resume bool) {
	principal, ok := admin.Authorize(r.Context(), admin.PermissionNodesWrite)
	if !ok {
		httpx.Error(w, 403, "permission denied")
		return
	}
	if a.lifecycle == nil {
		httpx.Error(w, 503, "Управление обслуживанием недоступно")
		return
	}
	if resume {
		if r.Method == http.MethodGet {
			instance, err := a.store.GetActiveNodeInstance(id)
			if err != nil {
				httpx.StoreError(w, err)
				return
			}
			httpx.JSON(w, 200, map[string]string{"ssh_ip": instance.Host})
			return
		}
		var input struct {
			SSHIP string `json:"ssh_ip"`
		}
		if !httpx.Decode(w, r, &input) {
			return
		}
		op, err := a.lifecycle.Resume(r.Context(), id, principal.IdentityID, input.SSHIP)
		if err != nil {
			httpx.Error(w, 409, err.Error())
			return
		}
		a.recordAudit(r, audit.Event{Action: "nodes.resume", EntityType: "node", EntityID: id})
		httpx.JSON(w, 202, map[string]any{"operation_id": op})
		return
	}
	if err := a.lifecycle.Enter(r.Context(), id); err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	a.recordAudit(r, audit.Event{Action: "nodes.maintenance", EntityType: "node", EntityID: id})
	httpx.JSON(w, 200, map[string]string{"status": "maintenance"})
}
