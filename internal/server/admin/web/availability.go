package web

import (
	"errors"
	admin "laz/internal/server/admin"
	"laz/internal/server/common/availability"
	httpx "laz/internal/server/common/web"
	"net/http"
)

func (a *App) availabilityCountries(w http.ResponseWriter, r *http.Request) {
	if a.availability == nil {
		httpx.Error(w, 503, "monitor unavailable")
		return
	}
	codes, err := a.availability.Countries(r.Context())
	if err != nil {
		httpx.PrivateError(w, 502, "Globalping недоступен", err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"countries": codes})
}
func (a *App) availabilityHandler(w http.ResponseWriter, r *http.Request) {
	if a.availability == nil {
		httpx.Error(w, 503, "monitor unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodPost {
		p, ok := admin.PrincipalFromContext(r.Context())
		if !ok || !admin.HasPermission(p, admin.PermissionSettingsWrite) {
			httpx.Error(w, 403, "permission denied")
			return
		}
		if err := a.availability.Trigger(r.Context()); err != nil {
			if !errors.Is(err, availability.ErrBusy) && !errors.Is(err, availability.ErrCooldown) && !errors.Is(err, availability.ErrDisabled) && !errors.Is(err, availability.ErrInvalidTarget) {
				httpx.StoreError(w, err)
				return
			}
			status := 400
			if errors.Is(err, availability.ErrBusy) {
				status = 409
			}
			if errors.Is(err, availability.ErrCooldown) {
				status = 429
			}
			httpx.Error(w, status, err.Error())
			return
		}
		httpx.JSON(w, 202, map[string]bool{"accepted": true})
		return
	}
	result, err := a.availability.Snapshot(r.Context())
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	httpx.JSON(w, 200, result)
}
