package web

import (
	"context"
	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	adminauth "laz/internal/server/admin"
	"laz/internal/server/agent/operations"
	httpx "laz/internal/server/common/web"
	"net/http"
	"strings"
	"time"
)

func (a *App) retryInstallation(w http.ResponseWriter, r *http.Request) {
	a.controlInstallation(w, r, false)
}
func (a *App) cancelInstallation(w http.ResponseWriter, r *http.Request) {
	a.controlInstallation(w, r, true)
}
func (a *App) controlInstallation(w http.ResponseWriter, r *http.Request, cancel bool) {
	id, ok := httpx.ParseUUID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	control, ok := a.operations.(operations.InstallationControl)
	if !ok {
		httpx.Error(w, http.StatusServiceUnavailable, "Installation recovery is unavailable")
		return
	}
	var err error
	if cancel {
		err = control.CancelInstallation(r.Context(), id)
	} else {
		err = control.RetryInstallation(r.Context(), id)
	}
	if err != nil {
		httpx.Error(w, http.StatusConflict, err.Error())
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]bool{"accepted": true})
}

func (a *App) installationDNSPlan(w http.ResponseWriter, r *http.Request) {
	if _, ok := adminauth.Authorize(r.Context(), adminauth.PermissionNodesWrite); !ok {
		httpx.Error(w, 403, "permission denied")
		return
	}
	id, ok := httpx.ParseUUID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	op, err := a.operations.GetOperation(r.Context(), id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if (!strings.HasSuffix(op.Kind, ".install") && op.CurrentStep != operations.SettingsDNS) || (op.State != "failed" && op.State != "expired" && op.State != "cancelled") {
		httpx.Error(w, 409, "DDNS: обновление плана доступно для остановленной установки")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	if r.Method == http.MethodGet {
		plan, err := a.networkDNS().RecoveryPreview(ctx, op.NodeID, op.ID)
		if err != nil {
			ddnsError(w, err)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		httpx.JSON(w, 200, map[string]any{"plan": plan})
		return
	}
	var in struct {
		PlanID util.UUID `json:"plan_id"`
	}
	if !httpx.DecodeStrict(w, r, &in) {
		return
	}
	if err = a.networkDNS().ConfirmRecovery(ctx, op.NodeID, op.ID, in.PlanID); err != nil {
		ddnsError(w, err)
		return
	}
	httpx.JSON(w, 200, map[string]bool{"accepted": true})
}

func (a *App) retryDNS(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ParseUUID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	control, ok := a.operations.(interface {
		RetryDNS(context.Context, util.UUID) error
	})
	if !ok {
		httpx.Error(w, 503, "DNS recovery unavailable")
		return
	}
	if err := control.RetryDNS(r.Context(), id); err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	httpx.JSON(w, 202, map[string]bool{"accepted": true})
}
