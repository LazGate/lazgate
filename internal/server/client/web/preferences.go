package web

import (
	httpx "laz/internal/server/common/web"
	"net/http"
)

func (a *App) userPreferences(w http.ResponseWriter, r *http.Request) {
	ctx, ok := a.authenticateStrong(w, r, r.Method != http.MethodGet)
	if !ok {
		return
	}
	httpx.UserPreferences(w, r, a.store, ctx.Session.IdentityID)
}
