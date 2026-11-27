package web

import (
	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	admin "laz/internal/server/admin"
	httpx "laz/internal/server/common/web"
	"net/http"
	"strconv"
)

func (a *App) unreadNotifications(w http.ResponseWriter, r *http.Request) {
	p, ok := admin.PrincipalFromContext(r.Context())
	if !ok || !admin.HasPermission(p, admin.PermissionAdminRead) {
		httpx.Error(w, 403, "permission denied")
		return
	}
	if a.notifications == nil {
		httpx.Error(w, 503, "notifications unavailable")
		return
	}
	n, err := a.notifications.UnreadNotifications(r.Context(), p.IdentityID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, map[string]int{"unread": n})
}
func (a *App) listNotifications(w http.ResponseWriter, r *http.Request) {
	p, ok := admin.PrincipalFromContext(r.Context())
	if !ok || !admin.HasPermission(p, admin.PermissionAdminRead) {
		httpx.Error(w, 403, "permission denied")
		return
	}
	if a.notifications == nil {
		httpx.Error(w, 503, "notifications unavailable")
		return
	}
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 0 || n > 100000 {
			httpx.Error(w, 400, "invalid offset")
			return
		}
		offset = n
	}
	unread := r.URL.Query().Get("unread")
	if unread != "" && unread != "true" && unread != "false" {
		httpx.Error(w, 400, "invalid unread filter")
		return
	}
	page, e := a.notifications.ListNotifications(r.Context(), p.IdentityID, unread == "true", offset)
	if e != nil {
		httpx.StoreError(w, e)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, page)
}
func (a *App) readNotifications(w http.ResponseWriter, r *http.Request) {
	p, ok := admin.PrincipalFromContext(r.Context())
	if !ok || !admin.HasPermission(p, admin.PermissionAdminRead) {
		httpx.Error(w, 403, "permission denied")
		return
	}
	if a.notifications == nil {
		httpx.Error(w, 503, "notifications unavailable")
		return
	}
	var id util.UUID
	if raw := chi.URLParam(r, "id"); raw != "" {
		var e error
		id, e = util.Parse(raw)
		if e != nil || id.IsZero() {
			httpx.Error(w, 400, "invalid UUID")
			return
		}
	}
	if e := a.notifications.ReadNotifications(r.Context(), p.IdentityID, id); e != nil {
		httpx.StoreError(w, e)
		return
	}
	httpx.JSON(w, 200, map[string]bool{"ok": true})
}
