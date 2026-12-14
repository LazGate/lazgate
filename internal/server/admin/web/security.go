package web

import (
	"net/http"
	"strings"

	adminauthsvc "laz/internal/server/admin"
	httpx "laz/internal/server/common/web"
)

func (a *App) sameOriginGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !isMutatingMethod(r.Method) {
			next.ServeHTTP(w, r)
			return
		}
		if !httpx.SameOrigin(r, httpx.Subdomain(a.publicBaseURL, "admin")) {
			httpx.Error(w, http.StatusForbidden, "cross-site admin request rejected")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func isMutatingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func (a *App) limitMutations(next http.Handler) http.Handler {
	limited := a.rateLimits.LimitByIP(a.rateLimits.MutationsPerMinute)(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isMutatingMethod(r.Method) {
			limited.ServeHTTP(w, r)
		} else {
			next.ServeHTTP(w, r)
		}
	})
}

func (a *App) permissionGuard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		permission := a.permissionForRequest(r)
		if permission == "" {
			next.ServeHTTP(w, r)
			return
		}
		if _, ok := adminauthsvc.Authorize(r.Context(), permission); !ok {
			httpx.Error(w, http.StatusForbidden, "permission denied")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (a *App) permissionForRequest(r *http.Request) adminauthsvc.Permission {
	path := strings.TrimPrefix(r.URL.Path, a.webPrefix)
	if r.Method == http.MethodGet {
		if path == "/api/v1/audit-logs" || strings.HasPrefix(path, "/api/v1/audit-logs/") {
			return adminauthsvc.PermissionAuditRead
		}
		return adminauthsvc.PermissionAdminRead
	}
	if strings.HasPrefix(path, "/api/v1/users/") {
		return adminauthsvc.PermissionUsersWrite
	}
	if path == "/api/v1/application-settings" || path == "/api/v1/ddns" || strings.HasPrefix(path, "/api/v1/ddns/") {
		return adminauthsvc.PermissionSettingsWrite
	}
	if path == "/api/v1/access-policies" || strings.HasPrefix(path, "/api/v1/access-policies/") {
		return adminauthsvc.PermissionUsersWrite
	}
	if path == "/api/v1/enrollments" {
		return adminauthsvc.PermissionUsersWrite
	}
	if strings.HasPrefix(path, "/api/v1/nodes") || strings.HasPrefix(path, "/api/v1/cascades") {
		return adminauthsvc.PermissionNodesWrite
	}
	if strings.HasPrefix(path, "/api/v1/connections") {
		return adminauthsvc.PermissionAccessWrite
	}
	if path == "/api/v1/tokens" {
		return adminauthsvc.PermissionTokensWrite
	}
	if path == "/api/v1/qr" || strings.HasPrefix(path, "/api/v1/auth/") {
		return adminauthsvc.PermissionAdminRead
	}
	return adminauthsvc.PermissionAdminRead
}
