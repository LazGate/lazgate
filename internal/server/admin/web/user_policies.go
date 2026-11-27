package web

import (
	"net/http"

	"laz/internal/common/util"
	adminsvc "laz/internal/server/admin"
	"laz/internal/server/common/access"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

func (a *App) userConnectionPolicy(w http.ResponseWriter, r *http.Request, id util.UUID) {
	if r.Method != http.MethodGet {
		w.WriteHeader(405)
		return
	}
	user, err := a.store.GetUser(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	policy := access.New(a.store).EffectivePolicy(id)
	used, err := a.store.CountActiveConnectionsForUser(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"allowed_node_ids": policy.AllowedNodeIDs, "connection_limit": policy.ConnectionLimit, "used_connections": used, "creation_allowed": user.Status == model.UserStatusActive})
}

func (a *App) checkConnectionPolicy(w http.ResponseWriter, userID util.UUID, nodeID util.UUID) bool {
	err := access.New(a.store).ValidateNewConnections(userID, []util.UUID{nodeID})
	if err != nil {
		httpx.ServiceError(w, err)
		return false
	}
	return true
}

func (a *App) userPolicies(w http.ResponseWriter, r *http.Request, id util.UUID) {
	user, err := a.store.GetUser(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	switch r.Method {
	case http.MethodGet:
		assigned := map[util.UUID]bool{}
		for _, item := range a.store.ListUserPolicyTags(id) {
			assigned[item.TagID] = true
		}
		items := []map[string]string{}
		for _, tag := range a.store.ListPolicyTags() {
			if assigned[tag.ID] && tag.Status == model.StatusActive {
				items = append(items, map[string]string{"id": tag.ID.String(), "name": tag.Name})
			}
		}
		httpx.JSON(w, 200, map[string]any{"items": items})
	case http.MethodPut:
		if user.Status == model.UserStatusDeleted {
			httpx.Error(w, 409, "Пользователь удалён")
			return
		}
		var input struct {
			IDs []util.UUID `json:"policy_ids"`
		}
		if !httpx.Decode(w, r, &input) {
			return
		}
		if !httpx.RequireUUIDs(w, input.IDs...) {
			return
		}
		if input.IDs == nil || len(input.IDs) > 1000 {
			httpx.Error(w, 400, "Укажите список политик")
			return
		}
		ids := adminsvc.UniqueIDs(input.IDs)
		if err := a.store.SetUserPolicies(id, ids); err != nil {
			httpx.StoreError(w, err)
			return
		}
		a.recordAudit(r, auditsvc.Event{Action: "users.policies.update", EntityType: "user", EntityID: id, Details: map[string]any{"policy_ids": ids}})
		httpx.JSON(w, 200, map[string]string{"status": "ok"})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
