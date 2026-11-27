package web

import (
	"encoding/base64"
	"net/http"
	"strings"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
	subscriptionssvc "laz/internal/server/subscriptions"
)

func (a *App) hpSubscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	rawToken := strings.Trim(strings.TrimPrefix(r.URL.Path, "/hp/"), "/")
	token, ok := a.authenticateSubscriptionToken(w, rawToken)
	if !ok {
		return
	}
	connection, err := a.store.GetConnection(token.ConnectionID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	summary, err := a.store.Summary(connection.UserID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	profile := strings.TrimSpace(r.URL.Query().Get("profile"))
	if profile == "" {
		profile = "all"
	}
	meta := a.subscriptions.ProfileMeta(profile)
	if !meta.Found {
		httpx.Error(w, http.StatusNotFound, "profile not found")
		return
	}
	setHPProfileHeaders(w, meta)
	body := a.subscriptions.HPSubscriptionBody(token, summary)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (a *App) shortSubscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	id, err := accesstoken.Parse(strings.Trim(strings.TrimPrefix(r.URL.Path, "/c/"), "/"))
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	link, err := a.store.GetShortLink(id)
	if err != nil || link.Status != model.StatusActive {
		httpx.Error(w, http.StatusNotFound, "not found")
		return
	}
	token, ok, err := a.access.TokenByID(link.SubscriptionTokenID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if !ok {
		httpx.Error(w, http.StatusForbidden, "invalid token")
		return
	}
	connection, err := a.store.GetConnection(token.ConnectionID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	summary, err := a.store.Summary(connection.UserID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	meta := a.subscriptions.ProfileMeta(link.Profile)
	if !meta.Found {
		httpx.Error(w, http.StatusNotFound, "profile not found")
		return
	}
	setHPProfileHeaders(w, meta)
	body := a.subscriptions.HPSubscriptionBody(token, summary)
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (a *App) subscription(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	rawToken := strings.Trim(strings.TrimPrefix(r.URL.Path, "/sub/"), "/")
	token, ok := a.authenticateSubscriptionToken(w, rawToken)
	if !ok {
		return
	}
	connection, err := a.store.GetConnection(token.ConnectionID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	summary, err := a.store.Summary(connection.UserID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(a.subscriptions.ClosedSubscriptionBody(token, summary)))
}

func setHPProfileHeaders(w http.ResponseWriter, meta subscriptionssvc.ProfileMeta) {
	if meta.Routing != "" {
		w.Header().Set("routing", meta.Routing)
	}
	if meta.Title != "" {
		w.Header().Set("profile-title", meta.Title)
	}
	if meta.Announce != "" {
		w.Header().Set("announce", "base64:"+base64.StdEncoding.EncodeToString([]byte(meta.Announce)))
	}
}
