package web

import (
	"errors"
	"html"
	"laz/internal/server/common/storageerrors"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/httprate"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"

	clientselfservice "laz/internal/server/client"

	eventsvc "laz/internal/server/common/events"
	"laz/internal/server/common/model"

	appsettings "laz/internal/server/common/settings"
	"laz/internal/server/common/tokens"

	httpx "laz/internal/server/common/web"
	"laz/internal/server/common/web/ratelimit"

	subscriptionssvc "laz/internal/server/subscriptions"
)

type SubscriptionTokenFunc func(connectionID util.UUID, expiresAt time.Time) (accesstoken.Token, model.ConnectionSubscriptionToken, error)
type AbsoluteURLFunc func(r *http.Request, path string) string

type App struct {
	auth                         *clientselfservice.Auth
	store                        Store
	clientSelfService            *clientselfservice.Service
	events                       *eventsvc.Bus
	subscriptions                *subscriptionssvc.Service
	getOrCreateSubscriptionToken SubscriptionTokenFunc
	absoluteURL                  AbsoluteURLFunc
	connectAssets                http.Handler
	secret                       string
	rateLimits                   ratelimit.Config
	applicationSettings          *appsettings.Service
	appName                      string
}

type Config struct {
	Store                        Store
	ClientSelfService            *clientselfservice.Service
	Events                       *eventsvc.Bus
	Subscriptions                *subscriptionssvc.Service
	GetOrCreateSubscriptionToken SubscriptionTokenFunc
	AbsoluteURL                  AbsoluteURLFunc
	ConnectAssets                http.Handler
	Secret                       string
	RateLimits                   ratelimit.Config
	ApplicationSettings          *appsettings.Service
	AppName                      string
}

func New(config Config) *App {
	return &App{
		auth:                         clientselfservice.NewAuth(config.Store),
		store:                        config.Store,
		clientSelfService:            config.ClientSelfService,
		events:                       config.Events,
		subscriptions:                config.Subscriptions,
		getOrCreateSubscriptionToken: config.GetOrCreateSubscriptionToken,
		absoluteURL:                  config.AbsoluteURL,
		connectAssets:                config.ConnectAssets,
		secret:                       config.Secret,
		rateLimits:                   config.RateLimits.Normalize(),
		applicationSettings:          config.ApplicationSettings,
		appName:                      config.AppName,
	}
}

func (a *App) limitByIP(limit int) func(http.Handler) http.Handler {
	if !a.rateLimits.Enabled {
		return func(next http.Handler) http.Handler { return next }
	}
	return httprate.LimitByIP(limit, time.Minute)
}

func (a *App) connectPage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	rawToken := strings.Trim(strings.TrimPrefix(r.URL.Path, "/client/"), "/")
	parsedToken, err := accesstoken.Parse(rawToken)
	if err != nil || parsedToken.IsZero() {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	raw, err := httpx.AssetsFS.ReadFile("client/connect.html")
	if err != nil {
		httpx.PrivateError(w, http.StatusInternalServerError, "internal error", err)
		return
	}
	body := httpx.PrepareDocument(w, string(raw))
	body = strings.ReplaceAll(body, "__CONNECT_DATA__", httpx.HTMLJSON(map[string]any{
		"token": rawToken,
	}))
	name := a.appName
	if a.applicationSettings != nil {
		settings, err := a.applicationSettings.Get()
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		name = settings.Name
	}
	if name == "" {
		name = "LazGate"
	}
	body = strings.ReplaceAll(body, "__APP_NAME__", html.EscapeString(name))
	zone := "UTC"
	if a.store != nil {
		zone = a.store.TelemetryTimezone()
	}
	body = strings.ReplaceAll(body, "__TIMEZONE__", html.EscapeString(zone))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow, noarchive")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}

func (a *App) configs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Token          string        `json:"token"`
		Answer         string        `json:"answer"`
		PoWNonce       string        `json:"pow_nonce"`
		ChallengeState liteChallenge `json:"challenge_state"`
	}
	if !httpx.DecodeStrict(w, r, &input) {
		return
	}
	parsedToken, err := accesstoken.Parse(input.Token)
	if err != nil || parsedToken.IsZero() {
		httpx.Error(w, http.StatusUnauthorized, "invalid token")
		return
	}
	token, ok := a.authenticatePortalToken(w, input.Token)
	if !ok {
		return
	}
	user, err := a.store.GetUser(token.UserID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if input.ChallengeState.Signature == "" && input.Answer == "" && input.PoWNonce == "" {
		challenge, err := a.newLiteChallenge(parsedToken, user.Username)
		if err != nil {
			httpx.Error(w, http.StatusForbidden, "user username is too short")
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"challenge": challenge, "pow_difficulty": liteChallengePoWBits})
		return
	}
	if !a.verifyLiteChallenge(parsedToken, user.Username, input.Answer, input.PoWNonce, input.ChallengeState) {
		httpx.Error(w, http.StatusForbidden, "invalid challenge")
		return
	}
	csrfToken := a.issueLiteCookie(w, r, parsedToken)
	summary, err := a.store.Summary(token.UserID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	payload := Summary(summary)
	policy := a.clientSelfService.EffectivePolicy(token.UserID)
	payload["policy"] = EffectivePolicyItem(policy)
	payload["nodes"] = a.allowedNodeViews(policy)
	payload["pin_enabled"] = a.pinEnabled(token.UserID)
	payload["csrf_token"] = csrfToken
	httpx.JSON(w, http.StatusOK, payload)
}

func (a *App) allowedNodeViews(policy model.EffectiveConnectionPolicy) []Node {
	allowed := make(map[util.UUID]struct{}, len(policy.AllowedNodeIDs))
	for _, id := range policy.AllowedNodeIDs {
		allowed[id] = struct{}{}
	}
	items := make([]Node, 0, len(allowed))
	for _, node := range a.store.ListNodes() {
		if _, ok := allowed[node.ID]; ok && node.Status == model.StatusActive {
			items = append(items, NodeItem(node))
		}
	}
	return items
}

func (a *App) hpLink(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Token        string    `json:"token"`
		Profile      string    `json:"profile"`
		ConnectionID util.UUID `json:"connection_id"`
	}
	if !httpx.DecodeStrict(w, r, &input) {
		return
	}
	if input.ConnectionID.IsZero() {
		httpx.Error(w, http.StatusBadRequest, "connection_id is required")
		return
	}
	token, ok := a.authenticatePortalToken(w, input.Token)
	if !ok {
		return
	}
	if tokenHash, ok := a.authenticateLite(w, r); !ok {
		return
	} else if tokenHash != token.TokenHash {
		httpx.Error(w, http.StatusForbidden, "lite cookie token mismatch")
		return
	}
	profile := strings.TrimSpace(input.Profile)
	if profile == "" {
		profile = "all"
	}
	connection, err := a.store.GetConnection(input.ConnectionID)
	if err != nil || connection.UserID != token.UserID || connection.DesiredStatus == model.ConnectionStatusDeleted {
		httpx.Error(w, http.StatusForbidden, "connection is unavailable")
		return
	}
	_, linkToken, err := a.getOrCreateSubscriptionToken(connection.ID, time.Time{})
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	link, err := a.getOrCreateShortLink(r, linkToken, profile)
	if err != nil {
		if errors.Is(err, storageerrors.ErrNotFound) {
			httpx.StoreError(w, err)
			return
		}
		httpx.PrivateError(w, http.StatusBadGateway, "subscription link is unavailable", err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"id": link.ID, "url": link.EncryptedURL})
}

func (a *App) qr(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Token string `json:"token"`
		qrReference
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	token, ok := a.authenticatePortalToken(w, input.Token)
	if !ok {
		return
	}
	if tokenHash, ok := a.authenticateLite(w, r); !ok {
		return
	} else if tokenHash != token.TokenHash {
		httpx.Error(w, http.StatusForbidden, "lite cookie token mismatch")
		return
	}
	a.writeReferencedQRCode(w, input.qrReference, token.UserID)
}

func (a *App) pinEnabled(userID util.UUID) bool {
	return a.hasStrongPasswordCredential(userID)
}

func (a *App) hasStrongPasswordCredential(userID util.UUID) bool {
	identity, err := a.store.FindActiveUserIdentityByUserID(userID)
	if err != nil {
		return false
	}
	credential, err := a.store.GetAuthCredential(identity.ID, model.AuthCredentialTypePassword)
	return err == nil && credential.Status == model.StatusActive && strings.TrimSpace(credential.SecretHash) != ""
}

func (a *App) authenticatePortalToken(w http.ResponseWriter, raw string) (model.UserPortalToken, bool) {
	token, err := tokens.AuthenticatePortal(a.store, raw)
	if err != nil {
		httpx.Failure(w, err)
		return model.UserPortalToken{}, false
	}
	return token, true
}
