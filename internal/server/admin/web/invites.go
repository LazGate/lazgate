package web

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	accesstoken "laz/internal/common/security/token"
	"laz/internal/common/util"
	adminauthsvc "laz/internal/server/admin"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

const (
	adminInviteDefaultTTL = 24 * time.Hour
	adminInviteMaxTTL     = 7 * 24 * time.Hour
)

type adminInviteResponse struct {
	ID                     util.UUID               `json:"id"`
	Role                   string                  `json:"role"`
	Status                 model.AdminInviteStatus `json:"status"`
	ExpiresAt              time.Time               `json:"expires_at"`
	InvitedByIdentityID    util.UUID               `json:"invited_by_identity_id,omitempty"`
	InvitedByLoginSnapshot string                  `json:"invited_by_login_snapshot"`
	UsedByIdentityID       util.UUID               `json:"used_by_identity_id,omitempty"`
	UsedByLogin            string                  `json:"used_by_login,omitempty"`
	UsedByDisplayName      string                  `json:"used_by_display_name,omitempty"`
	UsedAt                 time.Time               `json:"used_at,omitempty"`
	RevokedAt              time.Time               `json:"revoked_at,omitempty"`
	Note                   string                  `json:"note"`
	CreatedAt              time.Time               `json:"created_at"`
	UpdatedAt              time.Time               `json:"updated_at"`
}

func (a *App) adminInvitesHandler(w http.ResponseWriter, r *http.Request) {
	if !a.requireOwner(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		a.listAdminInvites(w, r)
	case http.MethodPost:
		a.createAdminInvite(w, r)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (a *App) adminInviteSubroutes(w http.ResponseWriter, r *http.Request) {
	if !a.requireOwner(w, r) {
		return
	}
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, a.webPrefix+"/api/v1/admin-invites/"), "/")
	parts := strings.Split(path, "/")
	if len(parts) == 2 && parts[1] == "revoke" && r.Method == http.MethodPost {
		id, err := util.Parse(parts[0])
		if err != nil || id.IsZero() {
			httpx.Error(w, http.StatusBadRequest, "invalid invite id")
			return
		}
		invite, err := a.store.RevokeAdminInvite(id)
		if err != nil {
			httpx.Error(w, http.StatusNotFound, "invite not found or not active")
			return
		}
		a.recordAudit(r, auditsvc.Event{Action: "admin.invite_revoke", EntityType: "admin_invite", EntityID: invite.ID})
		httpx.JSON(w, http.StatusOK, map[string]any{"invite": adminInviteJSON(invite)})
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}

func (a *App) listAdminInvites(w http.ResponseWriter, r *http.Request) {
	items := a.store.ListAdminInvites()
	out := make([]adminInviteResponse, 0, len(items))
	for _, item := range items {
		out = append(out, adminInviteJSON(item))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"invites": out})
}

func (a *App) createAdminInvite(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Role      string `json:"role"`
		ExpiresIn string `json:"expires_in"`
		TTL       string `json:"ttl"`
		Note      string `json:"note"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	role := model.AdminRole(strings.TrimSpace(input.Role))
	if !adminauthsvc.ValidAdminRole(role) {
		httpx.Error(w, http.StatusBadRequest, "valid role is required")
		return
	}
	ttl, err := parseInviteTTL(input.ExpiresIn, input.TTL)
	if err != nil {
		httpx.Error(w, http.StatusBadRequest, err.Error())
		return
	}
	principal, _ := adminauthsvc.PrincipalFromContext(r.Context())
	result, err := adminauthsvc.CreateAdminInvite(a.store, role, ttl, strings.TrimSpace(input.Note), principal.IdentityID, principal.Name)
	if err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to create invite")
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "admin.invite_create", EntityType: "admin_invite", EntityID: result.Invite.ID, Details: map[string]any{"role": role}})
	httpx.JSON(w, http.StatusCreated, map[string]any{"invite": adminInviteJSON(result.Invite), "invite_url": a.adminInviteURL(result.Token), "invite_code": result.Code, "expires_at": result.Invite.ExpiresAt})
}

func (a *App) enrollAdmin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !httpx.SameOrigin(r, httpx.Subdomain(a.publicBaseURL, "admin")) {
		httpx.Error(w, http.StatusForbidden, "cross-site admin request rejected")
		return
	}
	var input struct {
		InviteToken string `json:"invite_token"`
		InviteCode  string `json:"invite_code"`
		Login       string `json:"login"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	result, invite, err := adminauthsvc.EnrollAdmin(a.store, a.adminAuth, adminauthsvc.EnrollAdminInput{InviteToken: input.InviteToken, InviteCode: input.InviteCode, Login: input.Login, DisplayName: input.DisplayName, Password: input.Password})
	if err != nil {
		httpx.Failure(w, err)
		return
	}

	setAdminAuthCookies(w, r, NewSessionCookie(a.adminAuth, result.SessionToken), NewRefreshCookie(a.adminAuth, result.RefreshToken, result.Session.RefreshExpiresAt))
	a.recordAudit(r.WithContext(adminauthsvc.WithPrincipal(r.Context(), result.Principal)), auditsvc.Event{Action: "admin.enroll", EntityType: "admin_identity", EntityID: result.Principal.IdentityID, Details: map[string]any{"role": invite.Role}})
	httpx.JSON(w, http.StatusOK, adminAuthPayload(a.adminAuth, result))
}

func (a *App) adminInviteURL(token accesstoken.Token) string {
	path := a.webPrefix + "/invite/" + token.String()
	if a.publicBaseURL != "" {
		return httpx.Subdomain(a.publicBaseURL, "admin") + path
	}
	return path
}

func parseInviteTTL(values ...string) (time.Duration, error) {
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		ttl, err := time.ParseDuration(value)
		if err != nil || ttl <= 0 {
			return 0, fmt.Errorf("ttl must be a positive duration")
		}
		if ttl > adminInviteMaxTTL {
			return 0, fmt.Errorf("ttl must not exceed 7d")
		}
		return ttl, nil
	}
	return adminInviteDefaultTTL, nil
}

func adminInviteJSON(invite model.AdminInvite) adminInviteResponse {
	return adminInviteResponse{
		ID:                     invite.ID,
		Role:                   string(invite.Role),
		Status:                 invite.Status,
		ExpiresAt:              invite.ExpiresAt,
		InvitedByIdentityID:    invite.InvitedByIdentityID,
		InvitedByLoginSnapshot: invite.InvitedByLoginSnapshot,
		UsedByIdentityID:       invite.UsedByIdentityID,
		UsedByLogin:            invite.UsedByLogin,
		UsedByDisplayName:      invite.UsedByDisplayName,
		UsedAt:                 invite.UsedAt,
		RevokedAt:              invite.RevokedAt,
		Note:                   invite.Note,
		CreatedAt:              invite.CreatedAt,
		UpdatedAt:              invite.UpdatedAt,
	}
}
