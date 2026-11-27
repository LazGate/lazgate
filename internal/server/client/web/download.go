package web

import (
	"mime"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/tokens"
	httpx "laz/internal/server/common/web"
)

func (a *App) downloadConfig(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	var userID util.UUID
	if strings.HasPrefix(r.URL.Path, "/client/v1/session/") {
		ctx, ok := a.authenticateStrong(w, r, false)
		if !ok {
			return
		}
		userID = ctx.User.ID
	} else {
		hash, ok := a.authenticateLiteCookie(w, r, false)
		if !ok {
			return
		}
		portal, err := tokens.AuthenticatePortalHash(a.store, hash)
		if err != nil {
			httpx.Failure(w, err)
			return
		}
		userID = portal.UserID
	}
	id, err := util.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, "invalid config id")
		return
	}
	summary, err := a.store.Summary(userID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	for _, config := range ActiveConfigs(summary) {
		if config.ID != id {
			continue
		}
		var contentType, extension string
		switch config.Kind {
		case model.ConfigAppleRelay:
			contentType, extension = "application/x-apple-aspen-config", ".mobileconfig"
		case model.ConfigMasqueJSON:
			contentType, extension = "application/json", ".json"
		case model.ConfigAmneziaConf:
			contentType, extension = "text/plain; charset=utf-8", ".conf"
		default:
			continue
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": "vpn-" + config.ID.String() + extension}))
		_, _ = w.Write([]byte(config.Config))
		return
	}
	httpx.Error(w, http.StatusNotFound, "config not found")
}
