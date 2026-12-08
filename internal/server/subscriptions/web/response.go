package web

import (
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	accesstoken "laz/internal/common/security/token"
	httpx "laz/internal/server/common/web"
	"laz/internal/server/subscriptions"
)

func subscriptionRequest(w http.ResponseWriter, r *http.Request, prefix string, q url.Values) (token string, rules, ok bool) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	raw := strings.TrimPrefix(r.URL.Path, prefix)
	if q.Get("representation") != "karing-rules" {
		return raw, false, true
	}

	encoded, _, _ := strings.Cut(raw, "/")
	data, err := hex.DecodeString(encoded)
	if err != nil || len(data) != len(accesstoken.Token{}) || q.Get("client") != "karing" {
		httpx.Error(w, http.StatusBadRequest, "invalid rule-set request")
		return "", true, false
	}
	return accesstoken.Token(data).String(), true, true
}

func ruleSetParameters(w http.ResponseWriter, q url.Values) (profile string, index int, ok bool) {
	slug, err := hex.DecodeString(q.Get("profile"))
	index, indexErr := strconv.Atoi(q.Get("index"))
	if err != nil || indexErr != nil || len(slug) == 0 || len(slug) > 1024 {
		httpx.Error(w, http.StatusBadRequest, "invalid rule-set request")
		return "", 0, false
	}
	return string(slug), index, true
}

func (a *App) writeSubscription(w http.ResponseWriter, r *http.Request, result subscriptions.Export, client string) {
	if client != result.Client {
		httpx.Error(w, http.StatusBadRequest, "client does not match representation")
		return
	}
	if err := result.BindSubscriptionURL(a.absoluteURL(r, r.URL.RequestURI())); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "could not build subscription URLs")
		return
	}
	for key, value := range result.Headers() {
		w.Header().Set(key, value)
	}
	w.Header().Set("Content-Type", result.ContentType)
	_, _ = w.Write([]byte(result.Body))
}
