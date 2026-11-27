package web

import (
	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	adminsvc "laz/internal/server/admin"
	"laz/internal/server/common/problems"
	httpx "laz/internal/server/common/web"
	"net/http"
	"strconv"
)

func (a *App) listProblems(w http.ResponseWriter, r *http.Request) {
	if a.problems == nil {
		httpx.Error(w, 503, "problem journal unavailable")
		return
	}
	state := problems.State(r.URL.Query().Get("state"))
	if state != "" && state != problems.Active && state != problems.Closed && state != problems.Resolved {
		httpx.Error(w, 400, "invalid problem state")
		return
	}
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		var err error
		offset, err = strconv.Atoi(raw)
		if err != nil || offset < 0 || offset > 100000 {
			httpx.Error(w, 400, "invalid offset")
			return
		}
	}
	items, more, err := a.problems.ListProblems(r.Context(), state, offset)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, map[string]any{"items": items, "has_more": more})
}
func (a *App) getProblem(w http.ResponseWriter, r *http.Request) {
	if a.problems == nil {
		httpx.Error(w, 503, "problem journal unavailable")
		return
	}
	id, err := util.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, 400, "invalid UUID")
		return
	}
	p, err := a.problems.GetProblem(r.Context(), id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, p)
}
func (a *App) closeProblem(w http.ResponseWriter, r *http.Request) {
	principal, ok := adminsvc.PrincipalFromContext(r.Context())
	if !ok || (principal.Role != adminsvc.RoleOwner && principal.Role != adminsvc.RoleAdmin) {
		httpx.Error(w, 403, "permission denied")
		return
	}
	if a.problems == nil {
		httpx.Error(w, 503, "problem journal unavailable")
		return
	}
	id, err := util.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, 400, "invalid UUID")
		return
	}
	if err := a.problems.CloseProblem(r.Context(), id, principal.Name); err != nil {
		httpx.StoreError(w, err)
		return
	}
	httpx.JSON(w, 200, map[string]string{"status": "closed"})
}
