package web

import (
	"crypto/hmac"
	"net/http"
	"strconv"
	"strings"
	"time"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	clientsvc "laz/internal/server/client"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

const (
	strongCookiePurpose     = "strong-user-cookie-v1"
	strongRefreshPurpose    = "strong-user-refresh-v1"
	strongCSRFPurpose       = "strong-user-csrf-v1"
	strongCookieName        = "laz_user_session"
	strongRefreshCookieName = "laz_user_refresh"
)

func (a *App) issueStrongCookie(w http.ResponseWriter, r *http.Request, rawTokens clientsvc.StrongTokens) string {
	rawSession, rawRefresh := rawTokens.Access, rawTokens.Refresh
	expiresAt := time.Now().UTC().Add(clientsvc.StrongSessionTTL).Unix()
	value := a.signedValue(strongCookiePurpose, rawSession.Hash(), expiresAt)
	http.SetCookie(w, &http.Cookie{Name: strongCookieName, Value: value, Path: "/client/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: requestIsHTTPS(r), MaxAge: int(clientsvc.StrongSessionTTL.Seconds())})
	if !rawRefresh.IsZero() {
		a.issueStrongRefreshCookie(w, r, rawRefresh, time.Now().UTC().Add(clientsvc.StrongRefreshTTL))
	}
	return a.newStrongCSRF(value)
}

func (a *App) issueStrongRefreshCookie(w http.ResponseWriter, r *http.Request, rawRefresh accesstoken.Token, expiresAt time.Time) {
	value := a.signedValue(strongRefreshPurpose, rawRefresh.Hash(), expiresAt.Unix())
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	http.SetCookie(w, &http.Cookie{Name: strongRefreshCookieName, Value: value, Path: "/client/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: requestIsHTTPS(r), MaxAge: maxAge})
}

func (a *App) clearStrongCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: strongCookieName, Value: "", Path: "/client/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
	http.SetCookie(w, &http.Cookie{Name: strongRefreshCookieName, Value: "", Path: "/client/", HttpOnly: true, SameSite: http.SameSiteLaxMode, MaxAge: -1})
}

func (a *App) authenticateStrong(w http.ResponseWriter, r *http.Request, requireCSRF bool) (clientsvc.StrongAuthContext, bool) {
	cookie, err := r.Cookie(strongCookieName)
	if err == nil && strings.TrimSpace(cookie.Value) != "" {
		parts := strings.Split(cookie.Value, ":")
		if len(parts) == 3 && a.validateSignedCookie(strongCookiePurpose, cookie.Value) && (!requireCSRF || a.validateStrongCSRF(cookie.Value, r.Header.Get("X-CSRF-Token"))) {
			hash, parseErr := digest.ParseSHA256(parts[0])
			if parseErr != nil || hash.IsZero() {
				httpx.Error(w, http.StatusUnauthorized, "invalid strong cookie")
				return clientsvc.StrongAuthContext{}, false
			}
			session, err := a.store.GetActiveAuthSessionByTokenHash(hash)
			if err == nil {
				ctx, ok := a.auth.StrongContextFromSession(session)
				if ok {
					return ctx, true
				}
			}
		}
	}

	if requireCSRF {
		httpx.Error(w, http.StatusForbidden, "strong session and csrf required")
	} else {
		httpx.Error(w, http.StatusUnauthorized, "strong session required")
	}
	return clientsvc.StrongAuthContext{}, false
}

func (a *App) validateSignedCookie(purpose, value string) bool {
	parts := strings.Split(value, ":")
	if len(parts) != 3 {
		return false
	}
	expires, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().UTC().Unix() > expires {
		return false
	}
	return hmac.Equal([]byte(parts[2]), []byte(a.sign(purpose, parts[0]+":"+parts[1])))
}

func (a *App) newStrongCSRF(cookieValue string) string {
	expiresAt := time.Now().UTC().Add(clientsvc.StrongSessionTTL).Unix()
	return a.signedValue(strongCSRFPurpose, digest.Sum256([]byte(cookieValue)), expiresAt)
}

func (a *App) validateStrongRefreshCookie(value string) digest.SHA256 {
	parts := strings.Split(value, ":")
	if len(parts) != 3 || !a.validateSignedCookie(strongRefreshPurpose, value) {
		return digest.SHA256{}
	}
	hash, err := digest.ParseSHA256(parts[0])
	if err != nil {
		return digest.SHA256{}
	}
	return hash
}

func (a *App) validateStrongCSRF(cookieValue, csrf string) bool {
	parts := strings.Split(strings.TrimSpace(csrf), ":")
	if len(parts) != 3 || parts[0] != digest.Sum256([]byte(cookieValue)).String() {
		return false
	}
	expiresAt, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil || time.Now().UTC().Unix() > expiresAt {
		return false
	}
	return hmac.Equal([]byte(parts[2]), []byte(a.sign(strongCSRFPurpose, parts[0]+":"+parts[1])))
}

func strongAuthTimings(session model.AuthSession) map[string]any {
	now := time.Now().UTC()
	refreshAfter := session.ExpiresAt.Add(-2 * time.Minute)
	if refreshAfter.Before(now) {
		refreshAfter = now
	}
	return map[string]any{
		"access_expires_at":  session.ExpiresAt,
		"refresh_expires_at": session.RefreshExpiresAt,
		"refresh_after":      refreshAfter,
		"server_time":        now,
	}
}
