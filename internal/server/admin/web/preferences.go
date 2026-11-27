package web

import (
	adminsvc "laz/internal/server/admin"
	httpx "laz/internal/server/common/web"
	"net/http"
)

func (a *App) userPreferences(w http.ResponseWriter, r *http.Request) {
	p, ok := adminsvc.PrincipalFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	httpx.UserPreferences(w, r, a.store, p.IdentityID)
}
