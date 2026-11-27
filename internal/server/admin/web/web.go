package web

import (
	"encoding/json"
	"html"
	"net/http"
	"strings"

	hy2config "laz/internal/common/protocol/hysteria/config"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/server/agent/provisioning"
	httpx "laz/internal/server/common/web"
)

func (a *App) redirectToWebRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != a.webPrefix {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	http.Redirect(w, r, a.webPrefix+"/", http.StatusFound)
}

func (a *App) webIndex(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	page := strings.TrimPrefix(r.URL.Path, a.webPrefix)
	loginPath := a.webPrefix + "/login"
	if r.URL.Path == loginPath {
		a.serveWebFile(w, "admin/auth.html")
		return
	}
	if strings.HasPrefix(r.URL.Path, a.webPrefix+"/invite/") {
		a.serveWebFile(w, "admin/auth.html")
		return
	}
	administrationPath := strings.TrimSuffix(r.URL.Path, "/")
	if administrationPath == a.webPrefix+"/administration" || administrationPath == a.webPrefix+"/administration/invites" || administrationPath == a.webPrefix+"/administration/admins" || administrationPath == a.webPrefix+"/administration/settings" || administrationPath == a.webPrefix+"/administration/audit" || administrationPath == a.webPrefix+"/administration/policies" {
		a.serveWebFile(w, "admin/vue.html")
		return
	}
	nodesPath := a.webPrefix + "/nodes"
	if r.URL.Path == nodesPath || r.URL.Path == nodesPath+"/" || strings.HasPrefix(r.URL.Path, nodesPath+"/") {
		a.serveWebFile(w, "admin/vue.html")
		return
	}
	if r.URL.Path == a.webPrefix+"/" || page == "/users" || page == "/users/deleted" || strings.HasPrefix(page, "/user/") || page == "/cascades" || strings.HasPrefix(page, "/cascades/") {
		a.serveWebFile(w, "admin/vue.html")
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (a *App) serveWebFile(w http.ResponseWriter, path string) {
	raw, err := httpx.AssetsFS.ReadFile(path)
	if err != nil {
		httpx.PrivateError(w, http.StatusInternalServerError, "internal error", err)
		return
	}
	body := httpx.PrepareDocument(w, string(raw))
	body = strings.ReplaceAll(body, "__WEB_PREFIX__", html.EscapeString(a.webPrefix))
	zone := "UTC"
	if a.store != nil {
		zone = a.store.TelemetryTimezone()
	}
	body = strings.ReplaceAll(body, "__TIMEZONE__", html.EscapeString(zone))
	if strings.Contains(body, "__HYSTERIA_DEFAULTS__") {
		defaults, _ := json.Marshal(hy2config.Defaults())
		body = strings.ReplaceAll(body, "__HYSTERIA_DEFAULTS__", string(defaults))
	}
	if strings.Contains(body, "__MASQUE_DEFAULTS__") {
		defaults, _ := json.Marshal(masqueconfig.Defaults())
		body = strings.ReplaceAll(body, "__MASQUE_DEFAULTS__", string(defaults))
	}
	if strings.Contains(body, "__COUNTRY_CODES__") {
		codes, err := json.Marshal(provisioning.SupportedCountries())
		if err != nil {
			httpx.PrivateError(w, http.StatusInternalServerError, "internal error", err)
			return
		}
		body = strings.ReplaceAll(body, "__COUNTRY_CODES__", string(codes))
	}
	name := a.appName
	if a.applicationSettings != nil {
		settings, err := a.applicationSettings.Get()
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		name = settings.Name
	}
	body = strings.ReplaceAll(body, "__APP_NAME__", html.EscapeString(name))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(body))
}
