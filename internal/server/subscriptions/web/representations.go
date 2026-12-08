package web

import (
	"net/http"

	httpx "laz/internal/server/common/web"
	"laz/internal/server/subscriptions"
)

func (a *App) representation(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	raw, rules, ok := subscriptionRequest(w, r, "/export/", q)
	if !ok {
		return
	}
	token, ok := a.authenticateSubscriptionToken(w, raw)
	if !ok {
		return
	}
	c, err := a.store.GetConnection(token.ConnectionID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if rules {
		profile, index, ok := ruleSetParameters(w, q)
		if !ok {
			return
		}
		body, err := subscriptions.NewExporter(a.store).KaringRuleSet(c.UserID, c.ID, profile, q.Get("revision"), index)
		if err != nil {
			httpx.Error(w, 404, subscriptions.ExportErrorMessage(err))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
		return
	}
	result, err := subscriptions.NewExporter(a.store).Build(c.UserID, c.ID, q.Get("representation"), q.Get("profile"))
	if err != nil {
		httpx.Error(w, 400, subscriptions.ExportErrorMessage(err))
		return
	}
	if !result.Subscription {
		httpx.Error(w, 400, "subscription is unavailable for this representation")
		return
	}
	a.writeSubscription(w, r, result, q.Get("client"))
}
