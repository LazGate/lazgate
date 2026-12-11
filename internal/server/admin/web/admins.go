package web

import (
	"net/http"
	"strings"
	"time"

	"laz/internal/common/util"
	adminauthsvc "laz/internal/server/admin"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

type adminIdentityResponse struct {
	ID                 util.UUID    `json:"id"`
	Login              string       `json:"login"`
	DisplayName        string       `json:"display_name"`
	Role               string       `json:"role"`
	Status             model.Status `json:"status"`
	MustChangePassword bool         `json:"must_change_password"`
	LastSeenAt         time.Time    `json:"last_seen_at"`
	OnlineUntil        time.Time    `json:"online_until"`
	Online             bool         `json:"online"`
	CreatedAt          time.Time    `json:"created_at"`
	UpdatedAt          time.Time    `json:"updated_at"`
}

func (a *App) adminsHandler(w http.ResponseWriter, r *http.Request) {
	if !a.requireOwner(w, r) {
		return
	}
	switch r.Method {
	case http.MethodGet:
		a.listAdmins(w, r)
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (a *App) adminSubroutes(w http.ResponseWriter, r *http.Request) {
	path := strings.Trim(strings.TrimPrefix(r.URL.Path, a.webPrefix+"/api/v1/admins/"), "/")
	if path == "" {
		httpx.Error(w, http.StatusNotFound, "admin not found")
		return
	}
	parts := strings.Split(path, "/")
	id, err := util.Parse(parts[0])
	if err != nil || id.IsZero() {
		httpx.Error(w, http.StatusBadRequest, "invalid admin id")
		return
	}
	if len(parts) == 1 && r.Method == http.MethodPatch {
		if !a.requireOwner(w, r) {
			return
		}
		a.updateAdmin(w, r, id)
		return
	}
	if len(parts) == 2 && r.Method == http.MethodPost {
		switch parts[1] {
		case "reset-password":
			a.resetAdminPassword(w, r, id)
			return
		case "revoke-sessions":
			if !a.requireOwner(w, r) {
				return
			}
			a.revokeAdminSessions(w, r, id)
			return
		}
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}

func (a *App) requireOwner(w http.ResponseWriter, r *http.Request) bool {
	principal, ok := adminauthsvc.PrincipalFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return false
	}
	if principal.Role != adminauthsvc.RoleOwner {
		httpx.Error(w, http.StatusForbidden, "owner role required")
		return false
	}
	return true
}

func (a *App) listAdmins(w http.ResponseWriter, r *http.Request) {
	items, err := a.store.ListAdminIdentityProfilesChecked()
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	out := make([]adminIdentityResponse, 0, len(items))
	for _, item := range items {
		out = append(out, adminResponse(item))
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"admins": out})
}

func (a *App) updateAdmin(w http.ResponseWriter, r *http.Request, id util.UUID) {
	identity, profile, ok := a.adminIdentityProfile(w, id)
	if !ok {
		return
	}
	var input struct {
		Role        *string `json:"role"`
		Status      *string `json:"status"`
		DisplayName *string `json:"display_name"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	updated, err := adminauthsvc.UpdateAdministrator(a.store, identity, profile, adminauthsvc.UpdateAdminInput{Role: input.Role, Status: input.Status, DisplayName: input.DisplayName})
	if err != nil {
		httpx.Failure(w, err)
		return
	}
	updatedIdentity, updatedProfile := updated.Identity, updated.Profile

	a.recordAudit(r, auditsvc.Event{Action: "admin.identity_update", EntityType: "admin_identity", EntityID: identity.ID, Details: map[string]any{"role": updatedProfile.Role, "status": updatedIdentity.Status}})
	httpx.JSON(w, http.StatusOK, map[string]any{"admin": adminResponse(model.AdminIdentityProfile{Identity: updatedIdentity, Profile: updatedProfile})})
}

func (a *App) resetAdminPassword(w http.ResponseWriter, r *http.Request, id util.UUID) {
	principal, _ := adminauthsvc.PrincipalFromContext(r.Context())
	identity, _, ok := a.adminIdentityProfile(w, id)
	if !ok {
		return
	}
	var input struct {
		NewPassword     string `json:"new_password"`
		CurrentPassword string `json:"current_password"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	if identity.ID == principal.IdentityID {
		a.changeOwnAdminPassword(w, r, identity, input.CurrentPassword, input.NewPassword)
		return
	}
	if !a.requireOwner(w, r) {
		return
	}
	a.ownerResetAdminPassword(w, r, identity)
}

func (a *App) changeOwnAdminPassword(w http.ResponseWriter, r *http.Request, identity model.AuthIdentity, currentPassword string, newPassword string) {
	principal, _ := adminauthsvc.PrincipalFromContext(r.Context())
	kept, err := adminauthsvc.ChangeOwnAdminPassword(a.store, identity, currentPassword, newPassword, principal.SessionID)
	if err != nil {
		httpx.Failure(w, err)
		return
	}
	if !kept {
		a.recordAudit(r, auditsvc.Event{Action: "admin.password_change", EntityType: "admin_identity", EntityID: identity.ID, Details: map[string]any{"sessions": "all_revoked"}})
		httpx.JSON(w, http.StatusOK, map[string]any{"status": "ok", "session": "revoked"})
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "admin.password_change", EntityType: "admin_identity", EntityID: identity.ID, Details: map[string]any{"sessions": "other_revoked"}})
	httpx.JSON(w, http.StatusOK, map[string]any{"status": "ok", "session": "current_kept"})
}

func (a *App) ownerResetAdminPassword(w http.ResponseWriter, r *http.Request, identity model.AuthIdentity) {
	password, err := adminauthsvc.ResetAdminPassword(a.store, identity)
	if err != nil {
		httpx.Failure(w, err)
		return
	}

	a.recordAudit(r, auditsvc.Event{Action: "admin.password_reset", EntityType: "admin_identity", EntityID: identity.ID})
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, http.StatusOK, map[string]any{"status": "ok", "session": "target_revoked", "temporary_password": password})
}

func (a *App) revokeAdminSessions(w http.ResponseWriter, r *http.Request, id util.UUID) {
	identity, _, ok := a.adminIdentityProfile(w, id)
	if !ok {
		return
	}
	if err := a.store.RevokeAuthSessionsByIdentityID(identity.ID); err != nil {
		httpx.Error(w, http.StatusInternalServerError, "failed to revoke sessions")
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "admin.sessions_revoke", EntityType: "admin_identity", EntityID: identity.ID})
	httpx.JSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func (a *App) adminIdentityProfile(w http.ResponseWriter, id util.UUID) (model.AuthIdentity, model.AdminProfile, bool) {
	identity, err := a.store.GetAuthIdentity(id)
	if err != nil || identity.Kind != model.AuthIdentityKindAdmin {
		httpx.Error(w, http.StatusNotFound, "admin not found")
		return model.AuthIdentity{}, model.AdminProfile{}, false
	}
	profile, err := a.store.GetAdminProfile(identity.ID)
	if err != nil {
		httpx.Error(w, http.StatusNotFound, "admin profile not found")
		return model.AuthIdentity{}, model.AdminProfile{}, false
	}
	return identity, profile, true
}

func adminResponse(item model.AdminIdentityProfile) adminIdentityResponse {
	identity := item.Identity
	profile := item.Profile
	return adminIdentityResponse{ID: identity.ID, Login: identity.Login, DisplayName: identity.DisplayName, Role: string(profile.Role), Status: identity.Status, MustChangePassword: identity.MustChangePassword, LastSeenAt: item.LastSeenAt, OnlineUntil: item.OnlineUntil, Online: item.Online, CreatedAt: identity.CreatedAt, UpdatedAt: identity.UpdatedAt}
}
