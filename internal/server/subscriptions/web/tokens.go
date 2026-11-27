package web

import (
	"net/http"

	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

func (a *App) authenticateSubscriptionToken(w http.ResponseWriter, raw string) (model.ConnectionSubscriptionToken, bool) {
	token, err := a.access.Authenticate(raw)
	if err != nil {
		httpx.Failure(w, err)
		return model.ConnectionSubscriptionToken{}, false
	}
	return token, true
}
