package web

import (
	"net/http"

	accesstoken "laz/internal/common/security/token"
	httpx "laz/internal/server/common/web"
	"laz/internal/server/subscriptions"
)

func (a *App) groupRepresentation(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	raw, rules, ok := subscriptionRequest(w, r, "/export-group/", q)
	if !ok {
		return
	}
	token, err := accesstoken.Parse(raw)
	if err != nil {
		httpx.Error(w, 401, "invalid token")
		return
	}
	g, err := a.store.GroupByTokenHash(token.Hash())
	if err != nil {
		httpx.Error(w, 401, "invalid token")
		return
	}
	exporter := subscriptions.NewExporter(a.store)
	if rules {
		profile, index, ok := ruleSetParameters(w, q)
		if !ok {
			return
		}
		body, e := exporter.GroupKaringRuleSet(g.UserID, g.ID, q.Get("protocol"), profile, q.Get("revision"), index)
		if e != nil {
			httpx.Error(w, 404, subscriptions.ExportErrorMessage(e))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
		return
	}
	result, err := exporter.BuildGroup(g.UserID, g.ID, q.Get("protocol"), q.Get("representation"), q.Get("profile"))
	if err != nil {
		httpx.Error(w, 400, subscriptions.ExportErrorMessage(err))
		return
	}
	a.writeSubscription(w, r, result, q.Get("client"))
}
