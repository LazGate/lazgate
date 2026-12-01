package web

import (
	"github.com/go-chi/chi/v5"
	"laz/internal/server/agent/operations"
	httpx "laz/internal/server/common/web"
	"net/http"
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
