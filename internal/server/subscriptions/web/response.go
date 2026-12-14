package web

import (
	"net/http"
	"net/url"
	"strconv"

	httpx "laz/internal/server/common/web"
	"laz/internal/server/subscriptions"
)

func (a *App) subscription(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	link, ok := subscriptions.ParseLink(r.URL.Path)
	if !ok {
		httpx.Error(w, 400, "invalid subscription link")
		return
	}
	if link.Protocol == "" {
		a.representation(w, r, link)
	} else {
		a.groupRepresentation(w, r, link)
	}
}

func ruleSetIndex(w http.ResponseWriter, q url.Values) (int, bool) {
	index, err := strconv.Atoi(q.Get("index"))
	if err != nil || index < 0 {
		httpx.Error(w, 400, "invalid rule-set request")
		return 0, false
	}
	return index, true
}

func (a *App) writeSubscription(w http.ResponseWriter, r *http.Request, result subscriptions.Export, link subscriptions.Link) {
	if result.Client == "karing" {
		path, err := result.SubscriptionPath(link.Code, link.Protocol, link.Profile)
		if err != nil || result.BindSubscriptionURL(a.absoluteURL(r, path)) != nil {
			httpx.Error(w, 500, "could not build subscription URLs")
			return
		}
	}
	for key, value := range result.Headers() {
		w.Header().Set(key, value)
	}
	w.Header().Set("Content-Type", result.ContentType)
	_, _ = w.Write([]byte(result.Body))
}
