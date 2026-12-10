package web

import (
	"context"
	"io"
	"net/http"

	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	httpx "laz/internal/server/common/web"
)

type operationOutputStore interface {
	WriteActionOutput(context.Context, util.UUID, util.UUID, io.Writer) error
}

type logResponse struct {
	http.ResponseWriter
	wrote bool
}

func (w *logResponse) Write(p []byte) (int, error) { w.wrote = true; return w.ResponseWriter.Write(p) }

func (a *App) downloadOperationOutput(w http.ResponseWriter, r *http.Request) {
	// This endpoint shares authentication and journal-read authorization with
	// getNodeOperation. Operation and action identities are checked together.
	operation, ok := httpx.ParseUUID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	action, ok := httpx.ParseUUID(w, chi.URLParam(r, "action"))
	if !ok {
		return
	}
	store, ok := a.operations.(operationOutputStore)
	if !ok {
		httpx.Error(w, http.StatusServiceUnavailable, "Журнал операций недоступен")
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	disposition := "attachment"
	if r.URL.Query().Get("view") == "1" {
		disposition = "inline"
	}
	w.Header().Set("Content-Disposition", disposition+`; filename="`+action.String()+`.log"`)
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	stream := &logResponse{ResponseWriter: w}
	if err := store.WriteActionOutput(r.Context(), operation, action, stream); err != nil {
		if !stream.wrote {
			w.Header().Del("Content-Disposition")
			httpx.StoreError(w, err)
			return
		}
		// Abort rather than falsely presenting a truncated download as complete.
		panic(http.ErrAbortHandler)
	}
}
