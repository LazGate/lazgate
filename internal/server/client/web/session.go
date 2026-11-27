package web

import (
	"errors"
	"laz/internal/server/common/storageerrors"
	"net/http"
	"strings"
	"time"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"

	clientsvc "laz/internal/server/client"
	"laz/internal/server/common/access"
	"laz/internal/server/common/model"

	httpx "laz/internal/server/common/web"
)

func (a *App) setupPassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Token    string `json:"token"`
		Password string `json:"password"`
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
	user, err := a.store.GetUser(token.UserID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if a.hasStrongPasswordCredential(user.ID) {
		httpx.Error(w, http.StatusConflict, "password is already set; use login or recovery")
		return
	}
	rawSession, _, session, err := a.auth.SetupStrongUser(user, input.Password)
	if err != nil {
		writeClientSessionError(w, err)
		return
	}
	recoveryCode, recoveryHash, err := clientsvc.NewStrongRecoveryCode()
	if err != nil {
		httpx.PrivateError(w, http.StatusInternalServerError, "internal error", err)
		return
	}
	if _, err := a.store.CreateAuthRecoveryCode(model.AuthRecoveryCode{IdentityID: session.IdentityID, CodeHash: recoveryHash, Status: model.StatusActive}); err != nil {
		httpx.StoreError(w, err)
		return
	}
	csrf := a.issueStrongCookie(w, r, rawSession)
	payload := strongAuthTimings(session)
	payload["user"] = UserItem(user)
	payload["recovery_code"] = recoveryCode
	payload["recovery_method"] = "local_code"
	payload["csrf_token"] = csrf
	httpx.JSON(w, http.StatusCreated, payload)
}

func (a *App) login(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Token    string `json:"token"`
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	if strings.TrimSpace(input.Token) == "" {
		httpx.Error(w, http.StatusBadRequest, "token is required")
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
	user, err := a.store.GetUser(token.UserID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	rawSession, _, session, err := a.auth.LoginStrongUser(user, input.Password)
	if err != nil {
		writeClientSessionError(w, err)
		return
	}
	csrf := a.issueStrongCookie(w, r, rawSession)
	payload := strongAuthTimings(session)
	payload["session_token"] = rawSession.Access.String()
	payload["session"] = SessionItem(model.SessionView{ID: session.ID, UserID: user.ID, Status: session.Status, ExpiresAt: session.ExpiresAt, CreatedAt: session.CreatedAt, UpdatedAt: session.UpdatedAt})
	payload["user"] = UserItem(user)
	payload["csrf_token"] = csrf
	httpx.JSON(w, http.StatusOK, payload)
}

func (a *App) recover(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Token        string `json:"token"`
		RecoveryCode string `json:"recovery_code"`
		NewPassword  string `json:"new_password"`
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
	user, err := a.store.GetUser(token.UserID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if err := a.auth.ConsumeRecoveryCode(user.ID, input.RecoveryCode); err != nil {
		httpx.Failure(w, err)
		return
	}
	rawSession, _, session, err := a.auth.SetupStrongUser(user, input.NewPassword)
	if err != nil {
		writeClientSessionError(w, err)
		return
	}
	recoveryCode, recoveryHash, err := clientsvc.NewStrongRecoveryCode()
	if err != nil {
		httpx.PrivateError(w, http.StatusInternalServerError, "internal error", err)
		return
	}
	if _, err := a.store.CreateAuthRecoveryCode(model.AuthRecoveryCode{IdentityID: session.IdentityID, CodeHash: recoveryHash, Status: model.StatusActive}); err != nil {
		httpx.StoreError(w, err)
		return
	}
	csrf := a.issueStrongCookie(w, r, rawSession)
	httpx.JSON(w, http.StatusOK, map[string]any{
		"recovery_code":    recoveryCode,
		"recovery_method":  "local_code",
		"sessions_revoked": true,
		"csrf_token":       csrf,
	})
}

func (a *App) sameOriginGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS" && !a.sameOrigin(r) {
			httpx.Error(w, 403, "cross-site client request rejected")
			return
		}
		next.ServeHTTP(w, r)
	})
}
func (a *App) sameOrigin(r *http.Request) bool {
	base := ""
	if a.absoluteURL != nil {
		base = a.absoluteURL(r, "/")
	}
	return httpx.SameOrigin(r, base)
}

func (a *App) refresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !a.sameOrigin(r) {
		httpx.Error(w, http.StatusForbidden, "cross-site client request rejected")
		return
	}
	cookie, err := r.Cookie(strongRefreshCookieName)
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		httpx.Error(w, http.StatusUnauthorized, "refresh token required")
		return
	}
	refreshHash := a.validateStrongRefreshCookie(cookie.Value)
	if refreshHash.IsZero() {
		httpx.Error(w, http.StatusUnauthorized, "refresh token required")
		return
	}
	now := time.Now().UTC()
	accessCookie, err := r.Cookie(strongCookieName)
	if err != nil || !a.validateStrongCSRF(accessCookie.Value, r.Header.Get("X-CSRF-Token")) {
		httpx.Error(w, http.StatusForbidden, "strong session and csrf required")
		return
	}
	session, err := a.store.GetAuthSessionByRefreshHashForRotation(refreshHash, 10*time.Second)
	if err != nil || session.RefreshTokenHash.IsZero() || now.After(session.RefreshExpiresAt) || now.After(session.RefreshAbsoluteUntil) {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	rawSession, err := accesstoken.New()
	if err != nil {
		httpx.PrivateError(w, http.StatusInternalServerError, "internal error", err)
		return
	}
	rawRefresh, err := accesstoken.New()
	if err != nil {
		httpx.PrivateError(w, http.StatusInternalServerError, "internal error", err)
		return
	}
	rotation, err := a.store.RotateAuthRefreshToken(refreshHash, rawSession.Hash(), now.Add(clientsvc.StrongSessionTTL), rawRefresh.Hash(), now.Add(clientsvc.StrongRefreshTTL), 10*time.Second)
	if err != nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	session = rotation.Session
	if session.RefreshTokenHash.IsZero() || now.After(session.RefreshExpiresAt) || now.After(session.RefreshAbsoluteUntil) {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	ctx, ok := a.auth.StrongContextFromSessionIgnoringAccessExpiry(session)
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if rotation.Grace {
		rawRefresh = accesstoken.Token{}
	}
	csrf := a.issueStrongCookie(w, r, clientsvc.StrongTokens{Access: rawSession, Refresh: rawRefresh})
	payload := strongAuthTimings(session)
	payload["user"] = UserItem(ctx.User)
	payload["csrf_token"] = csrf
	httpx.JSON(w, http.StatusOK, payload)
}

func (a *App) logout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	a.clearLiteCookie(w)
	a.clearStrongCookie(w)
	if ctx, ok := a.authenticateStrong(httptestResponseWriter{}, r, false); ok && !ctx.Identity.ID.IsZero() {
		_ = a.store.RevokeAuthSessionsByIdentityID(ctx.Identity.ID)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (a *App) sessionConfigs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx, ok := a.authenticateStrong(w, r, false)
	if !ok {
		return
	}
	summary, err := a.store.Summary(ctx.User.ID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	payload := Summary(summary)
	policy := a.clientSelfService.EffectivePolicy(ctx.User.ID)
	payload["policy"] = EffectivePolicyItem(policy)
	payload["nodes"] = a.allowedNodeViews(policy)
	payload["pin_enabled"] = true
	if cookie, err := r.Cookie(strongCookieName); err == nil {
		payload["csrf_token"] = a.newStrongCSRF(cookie.Value)
	}
	for key, value := range strongAuthTimings(ctx.Session) {
		payload[key] = value
	}
	httpx.JSON(w, http.StatusOK, payload)
}

func (a *App) sessionConnections(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		a.createSessionConnections(w, r)
	case http.MethodDelete:
		a.deleteSessionConnection(w, r)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (a *App) createSessionConnections(w http.ResponseWriter, r *http.Request) {
	ctx, ok := a.authenticateStrong(w, r, true)
	if !ok {
		return
	}
	var input struct {
		ConnectionName string      `json:"connection_name"`
		NodeIDs        []util.UUID `json:"node_ids"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	for _, id := range input.NodeIDs {
		if id.IsZero() {
			httpx.Error(w, http.StatusBadRequest, "invalid node id")
			return
		}
	}
	result, err := a.clientSelfService.CreateConnections(r.Context(), clientsvc.CreateConnectionInput{UserID: ctx.User.ID, ConnectionName: input.ConnectionName, NodeIDs: input.NodeIDs})
	if err != nil {
		writeClientSessionError(w, err)
		return
	}
	successes := 0
	errorIDs := []string{}
	for _, item := range result.Results {
		if item.Err != nil {
			errorIDs = append(errorIDs, httpx.LogError(http.StatusBadGateway, item.Err))
			continue
		}
		successes++
	}
	status := http.StatusCreated
	if result.Partial {
		status = http.StatusMultiStatus
	}
	httpx.JSON(w, status, map[string]any{"connections": connectionResultViews(result.Results), "partial": result.Partial, "result_count": len(result.Results), "success_count": successes, "error_ids": errorIDs})
}

func (a *App) deleteSessionConnection(w http.ResponseWriter, r *http.Request) {
	ctx, ok := a.authenticateStrong(w, r, true)
	if !ok {
		return
	}
	var input struct {
		ConnectionID util.UUID `json:"connection_id"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	if input.ConnectionID.IsZero() {
		httpx.Error(w, http.StatusBadRequest, "connection_id is required")
		return
	}
	result, err := a.clientSelfService.DeleteConnection(r.Context(), ctx.User.ID, input.ConnectionID)
	if err != nil {
		writeClientSessionError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"connection": ConnectionItem(result.Connection)})
}

func (a *App) sessionRecoveryCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx, ok := a.authenticateStrong(w, r, true)
	if !ok {
		return
	}
	code, hash, err := clientsvc.NewStrongRecoveryCode()
	if err != nil {
		httpx.PrivateError(w, http.StatusInternalServerError, "internal error", err)
		return
	}
	if _, err := a.store.CreateAuthRecoveryCode(model.AuthRecoveryCode{IdentityID: ctx.Identity.ID, CodeHash: hash, Status: model.StatusActive}); err != nil {
		httpx.StoreError(w, err)
		return
	}
	_ = a.store.RevokeAuthSessionsByIdentityID(ctx.Identity.ID)
	httpx.JSON(w, http.StatusOK, map[string]any{"recovery_code": code, "recovery_method": "local_code", "sessions_revoked": true})
}

func (a *App) sessionHPLink(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx, ok := a.authenticateStrong(w, r, true)
	if !ok {
		return
	}
	var input struct {
		Profile      string    `json:"profile"`
		ConnectionID util.UUID `json:"connection_id"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	if input.ConnectionID.IsZero() {
		httpx.Error(w, http.StatusBadRequest, "connection_id is required")
		return
	}
	connection, err := a.store.GetConnection(input.ConnectionID)
	if err != nil || connection.UserID != ctx.User.ID || connection.DesiredStatus == model.ConnectionStatusDeleted {
		httpx.Error(w, http.StatusForbidden, "connection is unavailable")
		return
	}
	_, record, err := a.getOrCreateSubscriptionToken(input.ConnectionID, time.Time{})
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	profile := strings.TrimSpace(input.Profile)
	if profile == "" {
		profile = "all"
	}
	link, err := a.getOrCreateShortLink(r, record, profile)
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

func (a *App) sessionQR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx, ok := a.authenticateStrong(w, r, true)
	if !ok {
		return
	}
	var input qrReference
	if !httpx.Decode(w, r, &input) {
		return
	}
	a.writeReferencedQRCode(w, input, ctx.User.ID)
}

type httptestResponseWriter struct{}

func (httptestResponseWriter) Header() http.Header       { return http.Header{} }
func (httptestResponseWriter) Write([]byte) (int, error) { return 0, nil }
func (httptestResponseWriter) WriteHeader(int)           {}

func writeClientSessionError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, storageerrors.ErrNotFound):
		httpx.Error(w, http.StatusNotFound, "not found")
	case errors.Is(err, access.ErrForbidden), errors.Is(err, access.ErrConnectionLimitReached):
		httpx.Error(w, http.StatusForbidden, "forbidden")
	default:
		httpx.PrivateError(w, http.StatusBadRequest, "request failed", err)
	}
}

func connectionResultViews(items []clientsvc.ConnectionResult) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		out = append(out, map[string]any{"node": NodeItem(item.Node), "connection": ConnectionItem(item.Connection), "status": item.Status, "config_count": item.ConfigCount})
	}
	return out
}
