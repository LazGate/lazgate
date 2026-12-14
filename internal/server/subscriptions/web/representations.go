package web

import (
	"laz/internal/server/common/model"

	"net/http"

	httpx "laz/internal/server/common/web"
	"laz/internal/server/subscriptions"
)

func (a *App) representation(w http.ResponseWriter, r *http.Request, link subscriptions.Link) {
	raw := link.Code
	token, ok := a.authenticateSubscriptionToken(w, raw)
	if !ok {
		return
	}
	c, err := a.store.GetConnection(token.ConnectionID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if link.Rules {
		q := r.URL.Query()
		index, ok := ruleSetIndex(w, q)
		if !ok {
			return
		}
		body, err := subscriptions.NewExporter(a.store).KaringRuleSet(c.UserID, c.ID, link.Profile, q.Get("revision"), index)
		if err != nil {
			httpx.Error(w, 404, subscriptions.ExportErrorMessage(err))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
		return
	}
	if link.Representation == "hiddify-subscription" && c.Protocol == model.ProtocolAmneziaWG {
		link.Representation = "hiddify-awg"
	}
	result, err := subscriptions.NewExporter(a.store).Build(c.UserID, c.ID, link.Representation, link.Profile)
	if err != nil {
		httpx.Error(w, 400, subscriptions.ExportErrorMessage(err))
		return
	}
	if !result.Subscription {
		httpx.Error(w, 400, "subscription is unavailable for this representation")
		return
	}
	a.writeSubscription(w, r, result, link)
}
