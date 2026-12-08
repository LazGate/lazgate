package web

import (
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"

	accesstoken "laz/internal/common/security/token"
	httpx "laz/internal/server/common/web"
	"laz/internal/server/subscriptions"
)

func (a *App) representation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	raw := strings.TrimPrefix(r.URL.Path, "/export/")
	q := r.URL.Query()
	rules := q.Get("representation") == "karing-rules"
	if rules {
		encoded, _, _ := strings.Cut(raw, "/")
		data, err := hex.DecodeString(encoded)
		if err != nil || len(data) != 32 || q.Get("client") != "karing" {
			httpx.Error(w, 400, "invalid rule-set request")
			return
		}
		raw = accesstoken.Token(data).String()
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
		profile, err := hex.DecodeString(q.Get("profile"))
		index, indexErr := strconv.Atoi(q.Get("index"))
		if err != nil || indexErr != nil || len(profile) == 0 || len(profile) > 1024 {
			httpx.Error(w, 400, "invalid rule-set request")
			return
		}
		body, err := subscriptions.NewExporter(a.store).KaringRuleSet(c.UserID, c.ID, string(profile), q.Get("revision"), index)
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
	if q.Get("client") != result.Client {
		httpx.Error(w, 400, "client does not match representation")
		return
	}
	if err = result.BindSubscriptionURL(a.absoluteURL(r, r.URL.RequestURI())); err != nil {
		httpx.Error(w, 500, "could not build subscription URLs")
		return
	}
	for key, value := range result.Headers() {
		w.Header().Set(key, value)
	}
	w.Header().Set("Content-Type", result.ContentType)
	_, _ = w.Write([]byte(result.Body))
}
