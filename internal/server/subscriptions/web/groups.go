package web

import (
	"net/http"

	httpx "laz/internal/server/common/web"
	"laz/internal/server/subscriptions"
)

func (a *App) groupRepresentation(w http.ResponseWriter, r *http.Request, link subscriptions.Link) {
	raw := link.Code
	hash, err := a.access.TokenHash(raw)
	if err != nil {
		httpx.Error(w, 401, "invalid token")
		return
	}
	g, err := a.store.GroupByTokenHash(hash)
	if err != nil {
		httpx.Error(w, 401, "invalid token")
		return
	}
	exporter := subscriptions.NewExporter(a.store)
	protocol := link.Protocol
	if link.Rules {
		q := r.URL.Query()
		index, ok := ruleSetIndex(w, q)
		if !ok {
			return
		}
		body, e := exporter.GroupKaringRuleSet(g.UserID, g.ID, protocol, link.Profile, q.Get("revision"), index)
		if e != nil {
			httpx.Error(w, 404, subscriptions.ExportErrorMessage(e))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)
		return
	}
	result, err := exporter.BuildGroup(g.UserID, g.ID, protocol, link.Representation, link.Profile)
	if err != nil {
		httpx.Error(w, 400, subscriptions.ExportErrorMessage(err))
		return
	}
	a.writeSubscription(w, r, result, link)
}
