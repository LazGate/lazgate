package server

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	digest "laz/internal/common/digest"
	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestAdminRoutePrefixServesLoginAndAssets(t *testing.T) {
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, nil)

	for _, path := range []string{"/admin/login", "/admin/assets/vue/style.css", "/admin/assets/vue/admin.js", "/admin/assets/vue/auth.js", "/connect-assets/vue/client.js"} {
		req := apiTestRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d: %s", path, rr.Code, rr.Body.String())
		}
	}
}

func TestVueAuthenticationAssetsUseConfiguredPrefix(t *testing.T) {
	srv := newTestServer(t, Config{WebPrefix: "/fa-vue"}, nil)
	srv.SetAppName(`Test <App>`)
	for _, path := range []string{"/fa-vue/login", "/fa-vue/invite/example"} {
		rr := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rr, apiTestRequest(http.MethodGet, path, nil))
		body := rr.Body.String()
		if rr.Code != http.StatusOK || !strings.Contains(body, `/fa-vue/assets/vue/auth.js`) || !strings.Contains(body, `data-app-name="Test &lt;App&gt;"`) {
			t.Fatalf("expected Vue auth shell with safe configuration: status=%d body=%s", rr.Code, body)
		}
	}
	for _, path := range []string{"/fa-vue/assets/vue/auth.js", "/fa-vue/assets/vue/admin.js", "/fa-vue/assets/vue/style.css"} {
		rr := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rr, apiTestRequest(http.MethodGet, path, nil))
		if rr.Code != http.StatusOK || rr.Body.Len() == 0 {
			t.Fatalf("missing built frontend asset %s: run make frontend before server tests", path)
		}
		if rr.Header().Get("Cache-Control") != "no-cache" {
			t.Fatal("stable frontend entrypoints must revalidate after upgrades")
		}
	}
}

func TestVueAdminPagesServeConfiguredEntrypoint(t *testing.T) {
	srv := newTestServer(t, Config{WebPrefix: "/fa-vue"}, nil)
	for _, path := range []string{"/fa-vue/", "/fa-vue/users", "/fa-vue/users/deleted", "/fa-vue/user/example", "/fa-vue/user/example/deleted-connections", "/fa-vue/nodes", "/fa-vue/nodes/", "/fa-vue/nodes/example", "/fa-vue/nodes/example/settings", "/fa-vue/administration", "/fa-vue/administration/invites", "/fa-vue/administration/admins"} {
		rr := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rr, apiTestRequest(http.MethodGet, path, nil))
		body := rr.Body.String()
		if rr.Code != http.StatusOK || !strings.Contains(body, "/fa-vue/assets/vue/admin.js") {
			t.Fatalf("expected an isolated Vue user page for %s: status=%d body=%s", path, rr.Code, body)
		}
		if strings.Contains(body, "__WEB_PREFIX__") || strings.Contains(body, "__APP_NAME__") {
			t.Fatal("frontend configuration placeholders must be resolved")
		}
	}
}

func TestVueInstallPagesReceiveServerDefaults(t *testing.T) {
	srv := newTestServer(t, Config{WebPrefix: "/fa-vue"}, nil)
	for _, path := range []string{"/fa-vue/nodes/install/hysteria", "/fa-vue/nodes/install/amnezia"} {
		rr := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rr, apiTestRequest(http.MethodGet, path, nil))
		body := rr.Body.String()
		if rr.Code != http.StatusOK || !strings.Contains(body, "/fa-vue/assets/vue/admin.js") || strings.Contains(body, "__HYSTERIA_DEFAULTS__") || !strings.Contains(body, `"protect_internal":true`) {
			t.Fatalf("expected Vue install shell and server defaults for %s: status=%d", path, rr.Code)
		}
	}
}

func TestCurrentStatusRequiresAdminSessionAndReturnsLightweightCounters(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{WebPrefix: "/admin"}, st)
	unauthorized := httptest.NewRecorder()
	srv.Routes().ServeHTTP(unauthorized, apiTestRequest(http.MethodGet, "/admin/api/v1/status", nil))
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", unauthorized.Code)
	}
	_, token := createRouteTestAdminSession(t, srv, st, "status-owner", model.AdminRoleOwner)
	req := apiTestRequest(http.MethodGet, "/admin/api/v1/status?from_ms=1&to_ms=2", nil)
	req.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: token})
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)
	var payload map[string]json.RawMessage
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &payload) != nil {
		t.Fatalf("unexpected response: %d %s", rr.Code, rr.Body.String())
	}
	for _, field := range []string{"online_nodes", "total_nodes", "online_connections", "updated_at_ms"} {
		if _, ok := payload[field]; !ok {
			t.Fatalf("missing %s in %s", field, rr.Body.String())
		}
	}
	if len(payload) != 4 || rr.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("status must only expose uncached current counters: %s", rr.Body.String())
	}
}

func TestAdminManagementPageRouteServesEmbeddedApp(t *testing.T) {
	for _, prefix := range []string{"/admin", "/admin-local"} {
		handler := newTestServer(t, Config{WebPrefix: prefix}, nil).Routes()
		for _, path := range []string{"/administration/invites", "/administration/updates", "/administration/updates/?node_id=demo"} {
			t.Run(prefix+path, func(t *testing.T) {
				req := apiTestRequest(http.MethodGet, prefix+path, nil)
				rr := httptest.NewRecorder()
				handler.ServeHTTP(rr, req)
				if rr.Code != http.StatusOK {
					t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
				}
				if body := rr.Body.String(); !strings.Contains(body, prefix+"/assets/vue/admin.js") {
					t.Fatalf("expected Vue administration app, got %q", body)
				}
			})
		}
	}
}

func TestPrefixedAdminAPIRequiresSession(t *testing.T) {
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin-local"}, nil)

	req := apiTestRequest(http.MethodGet, "/admin-local/api/v1/auth/me", nil)
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected prefixed API 401 without session, got %d: %s", rr.Code, rr.Body.String())
	}

}

func TestAdminFrontendUsesPrefixedAPI(t *testing.T) {
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin-local"}, nil)

	for _, path := range []string{"/admin-local/login", "/admin-local/"} {
		req := apiTestRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		srv.Routes().ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d: %s", path, rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		if !strings.Contains(body, `data-web-prefix="/admin-local"`) {
			t.Fatalf("expected web prefix in %s html, got %q", path, body)
		}
	}
}

func TestAdminAuthMeReturnsPrincipal(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, st)
	_, rawSession := createRouteTestAdminSession(t, srv, st, "owner", model.AdminRoleOwner)

	req := apiTestRequest(http.MethodGet, "/admin/api/v1/auth/me", nil)
	req.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: rawSession})
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var body struct {
		Principal struct {
			Name        string   `json:"name"`
			Role        string   `json:"role"`
			Permissions []string `json:"permissions"`
		} `json:"principal"`
	}
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Principal.Name != "owner" || body.Principal.Role != "owner" {
		t.Fatalf("unexpected principal: %+v", body.Principal)
	}
	if len(body.Principal.Permissions) == 0 {
		t.Fatalf("expected permissions in principal: %+v", body.Principal)
	}
}

func TestAdminAuthMeRejectsMissingToken(t *testing.T) {
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, nil)

	req := apiTestRequest(http.MethodGet, "/admin/api/v1/auth/me", nil)
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)

	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAdminMutatingRoutesRejectCrossSiteOrigin(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, st)
	_, rawSession := createRouteTestAdminSession(t, srv, st, "owner", model.AdminRoleOwner)
	req := apiTestRequest(http.MethodPost, "/admin/api/v1/qr", bytes.NewBufferString(`{"value":"x"}`))
	req.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: rawSession})
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)

	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected 403, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAdminLoginSessionAndCSRF(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, st)
	createRouteTestAdmin(t, st, "owner", model.AdminRoleOwner, "owner-secure-password1!")

	loginReq := apiTestRequest(http.MethodPost, "/admin/api/v1/auth/login", strings.NewReader(`{"login":"owner","password":"owner-secure-password1!"}`))
	loginReq.Header.Set("Content-Type", "application/json")
	loginRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(loginRR, loginReq)
	if loginRR.Code != http.StatusOK {
		t.Fatalf("expected normal login 200, got %d: %s", loginRR.Code, loginRR.Body.String())
	}
	var login struct {
		CSRFToken string `json:"csrf_token"`
	}
	if err := json.NewDecoder(loginRR.Body).Decode(&login); err != nil {
		t.Fatal(err)
	}
	if login.CSRFToken == "" {
		t.Fatal("expected csrf token")
	}
	cookies := loginRR.Result().Cookies()
	accessCookie := findRouteTestCookie(cookies, srv.adminAuth.CookieName())
	refreshCookie := findRouteTestCookie(cookies, srv.adminAuth.RefreshCookieName())
	if accessCookie == nil || refreshCookie == nil {
		t.Fatalf("expected login access and refresh cookies, got %+v", cookies)
	}
	if accessCookie.Path != "/admin" || accessCookie.MaxAge != 600 || refreshCookie.MaxAge < 2390 || refreshCookie.MaxAge > 2400 {
		t.Fatalf("unexpected login cookie settings access=%+v refresh=%+v", accessCookie, refreshCookie)
	}

	refreshReq := apiTestRequest(http.MethodPost, "/admin/api/v1/auth/refresh", nil)
	refreshReq.Header.Set("X-CSRF-Token", login.CSRFToken)
	refreshReq.AddCookie(accessCookie)
	refreshReq.AddCookie(refreshCookie)
	refreshRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(refreshRR, refreshReq)
	if refreshRR.Code != http.StatusOK {
		t.Fatalf("expected refresh 200, got %d: %s", refreshRR.Code, refreshRR.Body.String())
	}
	var refresh struct {
		CSRFToken        string `json:"csrf_token"`
		AccessExpiresAt  string `json:"access_expires_at"`
		RefreshExpiresAt string `json:"refresh_expires_at"`
		RefreshAfter     string `json:"refresh_after"`
		ServerTime       string `json:"server_time"`
	}
	if err := json.NewDecoder(refreshRR.Body).Decode(&refresh); err != nil {
		t.Fatal(err)
	}
	if refresh.CSRFToken == "" || refresh.AccessExpiresAt == "" || refresh.RefreshExpiresAt == "" || refresh.RefreshAfter == "" || refresh.ServerTime == "" {
		t.Fatalf("expected refresh timings and csrf, got %+v", refresh)
	}
	rotatedAccessCookie := findRouteTestCookie(refreshRR.Result().Cookies(), srv.adminAuth.CookieName())
	rotatedRefreshCookie := findRouteTestCookie(refreshRR.Result().Cookies(), srv.adminAuth.RefreshCookieName())
	if rotatedAccessCookie == nil || rotatedRefreshCookie == nil || rotatedRefreshCookie.Value == refreshCookie.Value {
		t.Fatalf("expected rotated admin cookies, got access=%+v refresh=%+v", rotatedAccessCookie, rotatedRefreshCookie)
	}
	invalidRefreshReq := apiTestRequest(http.MethodPost, "/admin/api/v1/auth/refresh", nil)
	invalidRefreshReq.AddCookie(rotatedAccessCookie)
	invalidRefreshReq.AddCookie(rotatedRefreshCookie)
	invalidRefreshRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(invalidRefreshRR, invalidRefreshReq)
	if invalidRefreshRR.Code != http.StatusUnauthorized {
		t.Fatalf("expected missing csrf refresh rejection, got %d: %s", invalidRefreshRR.Code, invalidRefreshRR.Body.String())
	}

	noCSRFReq := apiTestRequest(http.MethodPost, "/admin/api/v1/qr", strings.NewReader(`{"value":"x"}`))
	noCSRFReq.Header.Set("Content-Type", "application/json")
	noCSRFReq.AddCookie(rotatedAccessCookie)
	noCSRFRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(noCSRFRR, noCSRFReq)
	if noCSRFRR.Code != http.StatusForbidden {
		t.Fatalf("expected missing csrf 403, got %d: %s", noCSRFRR.Code, noCSRFRR.Body.String())
	}

	qrReq := apiTestRequest(http.MethodPost, "/admin/api/v1/qr", strings.NewReader(`{"value":"x"}`))
	qrReq.Header.Set("Content-Type", "application/json")
	qrReq.Header.Set("X-CSRF-Token", refresh.CSRFToken)
	qrReq.AddCookie(rotatedAccessCookie)
	qrRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(qrRR, qrReq)
	if qrRR.Code != http.StatusOK {
		t.Fatalf("expected csrf-protected qr 200, got %d: %s", qrRR.Code, qrRR.Body.String())
	}

	logoutReq := apiTestRequest(http.MethodPost, "/admin/api/v1/auth/logout", nil)
	logoutReq.Header.Set("X-CSRF-Token", refresh.CSRFToken)
	logoutReq.AddCookie(rotatedAccessCookie)
	logoutReq.AddCookie(rotatedRefreshCookie)
	logoutRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(logoutRR, logoutReq)
	if logoutRR.Code != http.StatusOK {
		t.Fatalf("expected logout 200, got %d: %s", logoutRR.Code, logoutRR.Body.String())
	}
	logoutCookies := logoutRR.Result().Cookies()
	if len(logoutCookies) == 0 {
		t.Fatal("expected logout to clear session cookie")
	}
	clearedAccessCookie := findRouteTestCookie(logoutCookies, srv.adminAuth.CookieName())
	clearedRefreshCookie := findRouteTestCookie(logoutCookies, srv.adminAuth.RefreshCookieName())
	if clearedAccessCookie == nil || clearedRefreshCookie == nil || clearedAccessCookie.Path != rotatedAccessCookie.Path || clearedRefreshCookie.Path != rotatedRefreshCookie.Path || clearedAccessCookie.MaxAge != -1 || clearedRefreshCookie.MaxAge != -1 {
		t.Fatalf("expected logout to clear access and refresh cookies, got %+v", logoutCookies)
	}
}

func findRouteTestCookie(cookies []*http.Cookie, name string) *http.Cookie {
	for _, cookie := range cookies {
		if cookie.Name == name {
			return cookie
		}
	}
	return nil
}

func TestAdminViewerCannotWrite(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, st)
	viewer, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "viewer", Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAuthCredential(model.AuthCredential{IdentityID: viewer.ID, Type: model.AuthCredentialTypePassword, SecretHash: "unused", Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: viewer.ID, Role: model.AdminRoleViewer, Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	rawSession := testSessionToken("viewer-session")
	createdSession, err := st.CreateAuthSession(model.AuthSession{IdentityID: viewer.ID, TokenHash: testHash(rawSession), Status: model.StatusActive, ExpiresAt: time.Now().UTC().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	csrf := srv.adminAuth.NewCSRFToken(createdSession.ID)

	req := apiTestRequest(http.MethodPost, "/admin/api/v1/enrollments", strings.NewReader(`{"username":"qwerty"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", csrf)
	req.AddCookie(&http.Cookie{Name: "laz_admin_session", Value: rawSession})
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected viewer write 403, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAdminManagementOwnerOnlyAndInviteEnrollment(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "http://example.test", WebPrefix: "/admin"}, st)

	viewer := createRouteTestAdmin(t, st, "viewer", model.AdminRoleViewer, "viewer-secure-password1!")
	viewerRawSession := testSessionToken("viewer-admins-session")
	viewerSession, err := st.CreateAuthSession(model.AuthSession{IdentityID: viewer.ID, TokenHash: testHash(viewerRawSession), Status: model.StatusActive, ExpiresAt: time.Now().UTC().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/admin/api/v1/admins", "/admin/api/v1/admin-invites"} {
		viewerReq := apiTestRequest(http.MethodGet, path, nil)
		viewerReq.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(viewerSession.ID))
		viewerReq.AddCookie(&http.Cookie{Name: "laz_admin_session", Value: viewerRawSession})
		viewerRR := httptest.NewRecorder()
		srv.Routes().ServeHTTP(viewerRR, viewerReq)
		if viewerRR.Code != http.StatusForbidden {
			t.Fatalf("expected viewer %s 403, got %d: %s", path, viewerRR.Code, viewerRR.Body.String())
		}
	}

	ownerSession, ownerRawSession := createRouteTestAdminSession(t, srv, st, "owner", model.AdminRoleOwner)
	createAdmin := apiTestRequest(http.MethodPost, "/admin/api/v1/admins", strings.NewReader(`{"login":"ops","display_name":"Ops Admin","role":"admin","password":"ops-secure-password1!"}`))
	createAdmin.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(ownerSession.ID))
	createAdmin.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: ownerRawSession})
	createAdmin.Header.Set("Content-Type", "application/json")
	createAdminRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(createAdminRR, createAdmin)
	if createAdminRR.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected direct create admin 405, got %d: %s", createAdminRR.Code, createAdminRR.Body.String())
	}

	createInvite := apiTestRequest(http.MethodPost, "/admin/api/v1/admin-invites", strings.NewReader(`{"role":"viewer","ttl":"24h","note":"readonly"}`))
	createInvite.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(ownerSession.ID))
	createInvite.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: ownerRawSession})
	createInvite.Header.Set("Content-Type", "application/json")
	createInviteRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(createInviteRR, createInvite)
	if createInviteRR.Code != http.StatusCreated {
		t.Fatalf("expected create invite 201, got %d: %s", createInviteRR.Code, createInviteRR.Body.String())
	}
	var inviteBody struct {
		InviteURL  string `json:"invite_url"`
		InviteCode string `json:"invite_code"`
		Invite     struct {
			ID util.UUID `json:"id"`
		} `json:"invite"`
	}
	if err := json.NewDecoder(createInviteRR.Body).Decode(&inviteBody); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(inviteBody.InviteURL, "/admin/invite/") || inviteBody.InviteCode == "" {
		t.Fatalf("expected one-time invite url and code, got %+v", inviteBody)
	}
	inviteToken := inviteBody.InviteURL[strings.LastIndex(inviteBody.InviteURL, "/")+1:]
	enroll := apiTestRequest(http.MethodPost, "/admin/api/v1/auth/enroll-admin", strings.NewReader(fmt.Sprintf(`{"invite_token":%q,"invite_code":%q,"login":"readonly","display_name":"Read Only","password":"viewer-secure-password1!"}`, inviteToken, inviteBody.InviteCode)))
	enroll.Header.Set("Content-Type", "application/json")
	enrollRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(enrollRR, enroll)
	if enrollRR.Code != http.StatusOK {
		t.Fatalf("expected enroll 200, got %d: %s", enrollRR.Code, enrollRR.Body.String())
	}
	readonly, err := st.FindActiveAdminIdentityByLogin("readonly")
	if err != nil {
		t.Fatal(err)
	}
	profile, err := st.GetAdminProfile(readonly.ID)
	if err != nil || profile.Role != model.AdminRoleViewer {
		t.Fatalf("expected viewer profile, got profile=%+v err=%v", profile, err)
	}
	used, err := st.GetAdminInvite(inviteBody.Invite.ID)
	if err != nil || used.Status != model.AdminInviteStatusUsed {
		t.Fatalf("expected used invite, got invite=%+v err=%v", used, err)
	}
	listInvites := apiTestRequest(http.MethodGet, "/admin/api/v1/admin-invites", nil)
	listInvites.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(ownerSession.ID))
	listInvites.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: ownerRawSession})
	listInvitesRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(listInvitesRR, listInvites)
	if listInvitesRR.Code != http.StatusOK {
		t.Fatalf("expected list invites 200, got %d: %s", listInvitesRR.Code, listInvitesRR.Body.String())
	}
	var listInvitesBody struct {
		Invites []struct {
			ID                util.UUID `json:"id"`
			UsedByLogin       string    `json:"used_by_login"`
			UsedByDisplayName string    `json:"used_by_display_name"`
		} `json:"invites"`
	}
	if err := json.NewDecoder(listInvitesRR.Body).Decode(&listInvitesBody); err != nil {
		t.Fatal(err)
	}
	foundUsedInvite := false
	for _, invite := range listInvitesBody.Invites {
		if invite.ID == inviteBody.Invite.ID {
			foundUsedInvite = invite.UsedByLogin == "readonly" && invite.UsedByDisplayName == "Read Only"
			break
		}
	}
	if !foundUsedInvite {
		t.Fatalf("expected used admin login/name in invite list, got %+v", listInvitesBody.Invites)
	}
	reuse := apiTestRequest(http.MethodPost, "/admin/api/v1/auth/enroll-admin", strings.NewReader(fmt.Sprintf(`{"invite_token":%q,"invite_code":%q,"login":"again","password":"again-secure-password1!"}`, inviteToken, inviteBody.InviteCode)))
	reuse.Header.Set("Content-Type", "application/json")
	reuseRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(reuseRR, reuse)
	if reuseRR.Code != http.StatusUnauthorized {
		t.Fatalf("expected invite reuse 401, got %d: %s", reuseRR.Code, reuseRR.Body.String())
	}
}

func TestAdminManagementListIncludesPresence(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, st)
	owner, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "owner", Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: owner.ID, Role: model.AdminRoleOwner, Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	session, err := st.CreateAuthSession(model.AuthSession{IdentityID: owner.ID, TokenHash: testHash(testSessionToken("owner-presence-raw")), Status: model.StatusActive, ExpiresAt: time.Now().UTC().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	lastSeen := time.Now().UTC().Add(-time.Minute).Truncate(time.Millisecond)
	onlineUntil := time.Now().UTC().Add(time.Minute).Truncate(time.Millisecond)
	if _, err := st.UpdateAuthSessionPresence(session.ID, lastSeen, onlineUntil); err != nil {
		t.Fatal(err)
	}

	req := apiTestRequest(http.MethodGet, "/admin/api/v1/admins", nil)
	req.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: testSessionToken("owner-presence-raw")})
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected admins 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var body struct {
		Admins []struct {
			ID          util.UUID `json:"id"`
			LastSeenAt  time.Time `json:"last_seen_at"`
			OnlineUntil time.Time `json:"online_until"`
			Online      bool      `json:"online"`
		} `json:"admins"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	var got *struct {
		ID          util.UUID `json:"id"`
		LastSeenAt  time.Time `json:"last_seen_at"`
		OnlineUntil time.Time `json:"online_until"`
		Online      bool      `json:"online"`
	}
	for i := range body.Admins {
		if body.Admins[i].ID == owner.ID {
			got = &body.Admins[i]
		}
	}
	if got == nil {
		t.Fatalf("expected owner in response, got %+v", body.Admins)
	}
	if !got.LastSeenAt.Equal(lastSeen) || !got.OnlineUntil.Equal(onlineUntil) || !got.Online {
		t.Fatalf("expected presence in response, got %+v", got)
	}
}

func TestAdminManagementRoleChangeRevokesSessions(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, st)
	admin, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "ops", Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: admin.ID, Role: model.AdminRoleAdmin, Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	rawSession := testSessionToken("ops-session")
	if _, err := st.CreateAuthSession(model.AuthSession{IdentityID: admin.ID, TokenHash: testHash(rawSession), Status: model.StatusActive, ExpiresAt: time.Now().UTC().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	ownerSession, ownerRawSession := createRouteTestAdminSession(t, srv, st, "role-owner", model.AdminRoleOwner)
	req := apiTestRequest(http.MethodPatch, "/admin/api/v1/admins/"+admin.ID.String(), strings.NewReader(`{"role":"viewer"}`))
	req.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(ownerSession.ID))
	req.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: ownerRawSession})
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected role update 200, got %d: %s", rr.Code, rr.Body.String())
	}
	if _, err := st.GetActiveAuthSessionByTokenHash(testHash(rawSession)); err == nil {
		t.Fatal("expected role change to revoke admin sessions")
	}
}

func TestAdminManagementSelfPasswordChangeSucceedsAndKeepsCurrentSession(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, st)
	hash, err := bcrypt.GenerateFromPassword([]byte("old-secure-password1!"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "ops", Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: admin.ID, Role: model.AdminRoleAdmin, Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAuthCredential(model.AuthCredential{IdentityID: admin.ID, Type: model.AuthCredentialTypePassword, SecretHash: string(hash), Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	currentRawSession := testSessionToken("self-current-session")
	currentSession, err := st.CreateAuthSession(model.AuthSession{IdentityID: admin.ID, TokenHash: testHash(currentRawSession), Status: model.StatusActive, ExpiresAt: time.Now().UTC().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	otherRawSession := testSessionToken("self-other-session")
	if _, err := st.CreateAuthSession(model.AuthSession{IdentityID: admin.ID, TokenHash: testHash(otherRawSession), Status: model.StatusActive, ExpiresAt: time.Now().UTC().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	req := apiTestRequest(http.MethodPost, "/admin/api/v1/admins/"+admin.ID.String()+"/reset-password", strings.NewReader(`{"current_password":"old-secure-password1!","new_password":"new-secure-password1!"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(currentSession.ID))
	req.AddCookie(&http.Cookie{Name: "laz_admin_session", Value: currentRawSession})
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected self change password 200, got %d: %s", rr.Code, rr.Body.String())
	}
	updated, err := st.GetAuthIdentity(admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if updated.MustChangePassword {
		t.Fatal("expected self password change to clear must_change_password")
	}
	if _, err := st.GetActiveAuthSessionByTokenHash(testHash(currentRawSession)); err != nil {
		t.Fatalf("expected current session to remain active: %v", err)
	}
	if _, err := st.GetActiveAuthSessionByTokenHash(testHash(otherRawSession)); err == nil {
		t.Fatal("expected self password change to revoke other sessions")
	}
	credential, err := st.GetAuthCredential(admin.ID, model.AuthCredentialTypePassword)
	if err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(credential.SecretHash), []byte("new-secure-password1!")) != nil {
		t.Fatal("expected credential to accept new password")
	}
}

func TestAdminManagementSelfPasswordChangeRejectsWrongCurrentPassword(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, st)
	hash, err := bcrypt.GenerateFromPassword([]byte("old-secure-password1!"), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	admin, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "ops", Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: admin.ID, Role: model.AdminRoleAdmin, Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAuthCredential(model.AuthCredential{IdentityID: admin.ID, Type: model.AuthCredentialTypePassword, SecretHash: string(hash), Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	rawSession := testSessionToken("wrong-current-session")
	session, err := st.CreateAuthSession(model.AuthSession{IdentityID: admin.ID, TokenHash: testHash(rawSession), Status: model.StatusActive, ExpiresAt: time.Now().UTC().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}

	req := apiTestRequest(http.MethodPost, "/admin/api/v1/admins/"+admin.ID.String()+"/reset-password", strings.NewReader(`{"current_password":"wrong-password","new_password":"new-secure-password1!"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(session.ID))
	req.AddCookie(&http.Cookie{Name: "laz_admin_session", Value: rawSession})
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("expected wrong current password 401, got %d: %s", rr.Code, rr.Body.String())
	}
	credential, err := st.GetAuthCredential(admin.ID, model.AuthCredentialTypePassword)
	if err != nil {
		t.Fatal(err)
	}
	if bcrypt.CompareHashAndPassword([]byte(credential.SecretHash), []byte("old-secure-password1!")) != nil {
		t.Fatal("expected credential to keep old password")
	}
}

func TestAdminManagementResetPasswordForcesChangeAndRevokesSessions(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, st)
	admin, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "ops", Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: admin.ID, Role: model.AdminRoleAdmin, Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAuthCredential(model.AuthCredential{IdentityID: admin.ID, Type: model.AuthCredentialTypePassword, SecretHash: "old", Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	rawSession := testSessionToken("reset-session")
	if _, err := st.CreateAuthSession(model.AuthSession{IdentityID: admin.ID, TokenHash: testHash(rawSession), Status: model.StatusActive, ExpiresAt: time.Now().UTC().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	ownerSession, ownerRawSession := createRouteTestAdminSession(t, srv, st, "reset-owner", model.AdminRoleOwner)
	req := apiTestRequest(http.MethodPost, "/admin/api/v1/admins/"+admin.ID.String()+"/reset-password", strings.NewReader(`{}`))
	req.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(ownerSession.ID))
	req.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: ownerRawSession})
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected reset password 200, got %d: %s", rr.Code, rr.Body.String())
	}
	var reset struct {
		TemporaryPassword string `json:"temporary_password"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &reset); err != nil || reset.TemporaryPassword == "" {
		t.Fatal("missing generated password")
	}
	credential, err := st.GetAuthCredential(admin.ID, model.AuthCredentialTypePassword)
	if err != nil || bcrypt.CompareHashAndPassword([]byte(credential.SecretHash), []byte(reset.TemporaryPassword)) != nil {
		t.Fatal("returned password does not match stored hash")
	}
	if rr.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("reset response can be cached")
	}
	updated, err := st.GetAuthIdentity(admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !updated.MustChangePassword {
		t.Fatal("expected password reset to set must_change_password")
	}
	if _, err := st.GetActiveAuthSessionByTokenHash(testHash(rawSession)); err == nil {
		t.Fatal("expected password reset to revoke admin sessions")
	}
}

func TestAdminManagementNonOwnerCannotResetOthers(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, st)
	viewer, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "viewer", Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: viewer.ID, Role: model.AdminRoleViewer, Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	target, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: "target", Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: target.ID, Role: model.AdminRoleAdmin, Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	rawSession := testSessionToken("viewer-reset-session")
	session, err := st.CreateAuthSession(model.AuthSession{IdentityID: viewer.ID, TokenHash: testHash(rawSession), Status: model.StatusActive, ExpiresAt: time.Now().UTC().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}

	req := apiTestRequest(http.MethodPost, "/admin/api/v1/admins/"+target.ID.String()+"/reset-password", strings.NewReader(`{}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(session.ID))
	req.AddCookie(&http.Cookie{Name: "laz_admin_session", Value: rawSession})
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)
	if rr.Code != http.StatusForbidden {
		t.Fatalf("expected non-owner reset other admin 403, got %d: %s", rr.Code, rr.Body.String())
	}
}

func TestAdminManagementProtectsLastActiveOwner(t *testing.T) {
	st := newRouteTestStore(t)
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, st)
	ownerSession, ownerRawSession := createRouteTestAdminSession(t, srv, st, "owner", model.AdminRoleOwner)
	owner, err := st.FindActiveAdminIdentityByLogin("owner")
	if err != nil {
		t.Fatal(err)
	}
	req := apiTestRequest(http.MethodPatch, "/admin/api/v1/admins/"+owner.ID.String(), strings.NewReader(`{"role":"admin"}`))
	req.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(ownerSession.ID))
	req.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: ownerRawSession})
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("expected last owner demotion 400, got %d: %s", rr.Code, rr.Body.String())
	}

	disableReq := apiTestRequest(http.MethodPatch, "/admin/api/v1/admins/"+owner.ID.String(), strings.NewReader(`{"status":"deleted"}`))
	disableReq.Header.Set("X-CSRF-Token", srv.adminAuth.NewCSRFToken(ownerSession.ID))
	disableReq.AddCookie(&http.Cookie{Name: srv.adminAuth.CookieName(), Value: ownerRawSession})
	disableReq.Header.Set("Content-Type", "application/json")
	disableRR := httptest.NewRecorder()
	srv.Routes().ServeHTTP(disableRR, disableReq)
	if disableRR.Code != http.StatusBadRequest {
		t.Fatalf("expected last owner disable 400, got %d: %s", disableRR.Code, disableRR.Body.String())
	}
}

func newRouteTestStore(t *testing.T) *store.SQLStore {
	t.Helper()
	dir := t.TempDir()
	st, err := store.OpenSQLiteWithAuth(dir+"/state.db", dir+"/auth.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func createRouteTestAdminSession(t *testing.T, srv *Server, st *store.SQLStore, login string, role model.AdminRole) (model.AuthSession, string) {
	t.Helper()
	if st == nil {
		st = newRouteTestStore(t)
		srv.store = st
		srv.SetAdminAuth(srv.secretKey)
	}
	identity := createRouteTestAdmin(t, st, login, role, login+"-secure-password1!")
	rawSession := testSessionToken(login + "-session")
	session, err := st.CreateAuthSession(model.AuthSession{IdentityID: identity.ID, TokenHash: testHash(rawSession), Status: model.StatusActive, ExpiresAt: time.Now().UTC().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	return session, rawSession
}

func createRouteTestAdmin(t *testing.T, st *store.SQLStore, login string, role model.AdminRole, password string) model.AuthIdentity {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		t.Fatal(err)
	}
	identity, err := st.CreateAuthIdentity(model.AuthIdentity{Kind: model.AuthIdentityKindAdmin, Login: login, DisplayName: login, Status: model.StatusActive})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAuthCredential(model.AuthCredential{IdentityID: identity.ID, Type: model.AuthCredentialTypePassword, SecretHash: string(hash), Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAdminProfile(model.AdminProfile{IdentityID: identity.ID, Role: role, Status: model.StatusActive}); err != nil {
		t.Fatal(err)
	}
	return identity
}

func testHash(value string) digest.SHA256 {
	token, err := accesstoken.Parse(value)
	if err != nil {
		panic(err)
	}
	return token.Hash()
}

func testSessionToken(label string) string {
	return accesstoken.Token(sha256.Sum256([]byte(label))).String()
}

func TestClientPageRouteServesConnectPage(t *testing.T) {
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, nil)
	token := testSessionToken("client-page")

	req := apiTestRequest(http.MethodGet, "/client/"+token, nil)
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Content-Type"); !strings.Contains(got, "text/html") {
		t.Fatalf("expected html content type, got %q", got)
	}
	if body := rr.Body.String(); !strings.Contains(body, token) {
		t.Fatalf("expected response body to contain token, got %q", body)
	}
}

func TestClientV1RoutesAreNotCapturedByClientPageRoute(t *testing.T) {
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, nil)

	req := apiTestRequest(http.MethodGet, "/client/v1/configs", nil)
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)

	if rr.Code != http.StatusMethodNotAllowed {
		t.Fatalf("expected API route 405 for GET /client/v1/configs, got %d: %s", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Content-Type"); strings.Contains(got, "text/html") {
		t.Fatalf("expected API route, got page content type %q", got)
	}
}

func TestClientStaticAssetsUseDedicatedPrefix(t *testing.T) {
	srv := newTestServer(t, Config{PublicBaseURL: "", WebPrefix: "/admin"}, nil)

	req := apiTestRequest(http.MethodGet, "/connect-assets/vue/client.js", nil)
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rr.Code, rr.Body.String())
	}
	if got := rr.Header().Get("Content-Type"); !strings.Contains(got, "javascript") {
		t.Fatalf("expected javascript content type, got %q", got)
	}
}

func TestVueClientPageUsesOwnEntrypoint(t *testing.T) {
	srv := newTestServer(t, Config{WebPrefix: "/fa-vue"}, nil)
	token := testSessionToken("vue-client-page")
	rr := httptest.NewRecorder()
	srv.Routes().ServeHTTP(rr, apiTestRequest(http.MethodGet, "/client/"+token, nil))
	body := rr.Body.String()
	if rr.Code != http.StatusOK || !strings.Contains(body, "/connect-assets/vue/client.js") || strings.Contains(body, "/fa-vue") {
		t.Fatal("client page must use its own Vue entrypoint without exposing the admin prefix")
	}
	if !strings.Contains(body, `"token":"`+token+`"`) || strings.Contains(body, "__CONNECT_DATA__") {
		t.Fatal("client token must be injected as escaped JSON")
	}
}

func TestSensitiveRoutesHaveBrowserSecurityHeaders(t *testing.T) {
	srv := newTestServer(t, Config{WebPrefix: "/admin"}, nil)
	handler := srv.Routes()
	for _, path := range []string{"/admin/login", "/admin/api/v1/status", "/client/" + accesstoken.Token{1}.String(), "/sub/invalid"} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, apiTestRequest(http.MethodGet, path, nil))
		for name, want := range map[string]string{"Cache-Control": "no-store", "Referrer-Policy": "no-referrer", "X-Content-Type-Options": "nosniff", "X-Frame-Options": "DENY"} {
			if w.Header().Get(name) != want {
				t.Errorf("%s: %s=%q", path, name, w.Header().Get(name))
			}
		}
	}
}
