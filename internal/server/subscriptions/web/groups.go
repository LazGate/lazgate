package web

import (
	"encoding/hex"
	accesstoken "laz/internal/common/security/token"
	httpx "laz/internal/server/common/web"
	"laz/internal/server/subscriptions"
	"net/http"
	"strconv"
	"strings"
)

func (a *App) groupRepresentation(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	raw := strings.TrimPrefix(r.URL.Path, "/export-group/")
	q := r.URL.Query()
	rules := q.Get("representation") == "karing-rules"
	if rules {
		encoded, _, _ := strings.Cut(raw, "/")
		b, err := hex.DecodeString(encoded)
		if err != nil || len(b) != 32 || q.Get("client") != "karing" {
			httpx.Error(w, 400, "invalid rule-set request")
			return
		}
		raw = accesstoken.Token(b).String()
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
		slug, e := hex.DecodeString(q.Get("profile"))
		index, e2 := strconv.Atoi(q.Get("index"))
		if e != nil || e2 != nil || len(slug) == 0 || len(slug) > 1024 {
			httpx.Error(w, 400, "invalid rule-set request")
			return
		}
		body, e := exporter.GroupKaringRuleSet(g.UserID, g.ID, q.Get("protocol"), string(slug), q.Get("revision"), index)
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
