package web

import (
	"net/http"
	"time"

	accesstoken "laz/internal/common/security/token"
	adminsvc "laz/internal/server/admin"
	httpx "laz/internal/server/common/web"
)

func NewSessionCookie(a *adminsvc.Authenticator, token accesstoken.Token) *http.Cookie {
	return &http.Cookie{Name: a.CookieName(), Value: token.String(), Path: a.CookiePath(), HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: false, MaxAge: int(a.SessionTTL().Seconds())}
}

func NewRefreshCookie(a *adminsvc.Authenticator, token accesstoken.Token, expiresAt time.Time) *http.Cookie {
	maxAge := int(time.Until(expiresAt).Seconds())
	if maxAge < 0 {
		maxAge = 0
	}
	return &http.Cookie{Name: a.RefreshCookieName(), Value: token.String(), Path: a.CookiePath(), HttpOnly: true, SameSite: http.SameSiteStrictMode, Secure: false, MaxAge: maxAge}
}

func ExpiredSessionCookie(a *adminsvc.Authenticator) *http.Cookie {
	return &http.Cookie{Name: a.CookieName(), Value: "", Path: a.CookiePath(), HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1}
}

func ExpiredRefreshCookie(a *adminsvc.Authenticator) *http.Cookie {
	return &http.Cookie{Name: a.RefreshCookieName(), Value: "", Path: a.CookiePath(), HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: -1}
}

func RequireAuth(auth *adminsvc.Authenticator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, _ := r.Cookie(auth.CookieName())
		raw := ""
		if cookie != nil {
			raw = cookie.Value
		}
		principal, session, ok := auth.AuthenticateSessionToken(raw)
		if !ok {
			httpx.Error(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if isMutatingAdminMethod(r.Method) && !auth.ValidateCSRF(session, r.Header.Get("X-CSRF-Token")) {
			httpx.Error(w, http.StatusForbidden, "csrf token required")
			return
		}
		next.ServeHTTP(w, r.WithContext(adminsvc.WithPrincipal(r.Context(), principal)))
	})
}

func isMutatingAdminMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}
