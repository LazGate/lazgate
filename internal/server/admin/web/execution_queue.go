package web

import (
	adminsvc "laz/internal/server/admin"
	"laz/internal/server/agent/operations"
	httpx "laz/internal/server/common/web"
	"net/http"
	"strconv"
)

func (a *App) executionQueueHandler(w http.ResponseWriter, r *http.Request) {
	reader, ok := a.operations.(operations.ExecutionQueue)
	if !ok {
		httpx.Error(w, 503, "execution queue unavailable")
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
	items, more, err := adminsvc.ExecutionQueuePage(r.Context(), reader, a.store, offset)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, map[string]any{"items": items, "has_more": more})
}
