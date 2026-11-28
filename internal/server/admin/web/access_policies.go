package web

import (
	"net/http"
	"strings"

	"laz/internal/common/util"
	adminsvc "laz/internal/server/admin"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

func (a *App) accessPolicies(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, a.webPrefix+"/api/v1/access-policies")
	id := strings.Trim(path, "/")
	if strings.Contains(id, "/") {
		w.WriteHeader(404)
		return
	}
	var policyID util.UUID
	if id != "" && !(r.Method == http.MethodGet && (id == "choices" || id == "options")) {
		var ok bool
		policyID, ok = httpx.ParseUUID(w, id)
		if !ok {
			return
		}
	}
	if r.Method == http.MethodGet && id == "choices" {
		items := []map[string]any{}
		for _, tag := range a.store.ListPolicyTags() {
			if tag.Status == model.StatusActive {
				items = append(items, map[string]any{"id": tag.ID.String(), "name": tag.Name, "allowed_node_ids": tag.AllowedNodeIDs, "all_nodes": tag.AllNodes, "connection_limit": tag.ConnectionLimit})
			}
		}
		httpx.JSON(w, 200, map[string]any{"items": items})
		return
	}
	if r.Method == http.MethodGet && id != "" && id != "options" {
		for _, tag := range a.store.ListPolicyTags() {
			if tag.ID != policyID || tag.Status != model.StatusActive {
				continue
			}
			nodes := []map[string]string{}
			for _, nodeID := range tag.AllowedNodeIDs {
				node, err := a.store.GetNode(nodeID)
				name := node.Name
				if err != nil {
					name = "Удалённый сервер"
				}
				nodes = append(nodes, map[string]string{"id": nodeID.String(), "name": name})
			}
			httpx.JSON(w, 200, map[string]any{"id": tag.ID.String(), "name": tag.Name, "all_nodes": tag.AllNodes, "connection_limit": tag.ConnectionLimit, "nodes": nodes})
			return
		}
		w.WriteHeader(404)
		return
	}
	if r.Method == http.MethodGet && id == "options" {
		nodes := []map[string]string{}
		users := []map[string]string{}
		for _, node := range a.store.ListNodes() {
			if node.Status == model.StatusActive {
				nodes = append(nodes, map[string]string{"id": node.ID.String(), "name": node.Name})
			}
		}
		for _, user := range a.store.ListUsers() {
			if user.Status != model.UserStatusDeleted {
				users = append(users, map[string]string{"id": user.ID.String(), "name": userLabel(user, user.ID)})
			}
		}
		httpx.JSON(w, 200, map[string]any{"nodes": nodes, "users": users})
		return
	}
	if r.Method == http.MethodGet && id == "" {
		assignments, err := a.store.ListPolicyAssignments()
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		users := map[util.UUID][]util.UUID{}
		for _, item := range assignments {
			users[item.TagID] = append(users[item.TagID], item.UserID)
		}
		items := []map[string]any{}
		for _, tag := range a.store.ListPolicyTags() {
			if tag.Status != model.StatusActive {
				continue
			}
			ids := users[tag.ID]
			if ids == nil {
				ids = []util.UUID{}
			}
			nodes := tag.AllowedNodeIDs
			if nodes == nil {
				nodes = []util.UUID{}
			}
			items = append(items, map[string]any{"id": tag.ID.String(), "name": tag.Name, "allowed_node_ids": nodes, "all_nodes": tag.AllNodes, "connection_limit": tag.ConnectionLimit, "user_ids": ids})
		}
		httpx.JSON(w, 200, map[string]any{"items": items})
		return
	}
	if r.Method == http.MethodDelete && id != "" {
		if err := a.store.DeleteAccessPolicy(policyID); err != nil {
			httpx.StoreError(w, err)
			return
		}
		a.recordAudit(r, auditsvc.Event{Action: "access_policies.delete", EntityType: "policy_tag", EntityID: policyID})
		httpx.JSON(w, 200, map[string]string{"status": "ok"})
		return
	}
	if (r.Method == http.MethodPost && id == "") || (r.Method == http.MethodPut && id != "") {
		var input struct {
			AllNodes bool        `json:"all_nodes"`
			Name     string      `json:"name"`
			Nodes    []util.UUID `json:"allowed_node_ids"`
			Limit    int         `json:"connection_limit"`
			Users    []util.UUID `json:"user_ids"`
		}
		if !httpx.Decode(w, r, &input) {
			return
		}
		if !httpx.RequireUUIDs(w, input.Users...) || !httpx.RequireUUIDs(w, input.Nodes...) {
			return
		}
		tag, err := adminsvc.SavePolicy(a.store, policyID, adminsvc.PolicyInput{AllNodes: input.AllNodes, Name: input.Name, Nodes: input.Nodes, Limit: input.Limit, Users: input.Users})
		if err != nil {
			httpx.Failure(w, err)
			return
		}
		action := "access_policies.update"
		if id == "" {
			action = "access_policies.create"
		}
		a.recordAudit(r, auditsvc.Event{Action: action, EntityType: "policy_tag", EntityID: tag.ID, Details: map[string]any{"name": tag.Name, "all_nodes": tag.AllNodes, "connection_limit": tag.ConnectionLimit, "allowed_node_ids": tag.AllowedNodeIDs, "user_ids": adminsvc.UniqueIDs(input.Users)}})
		httpx.JSON(w, 200, map[string]string{"id": tag.ID.String()})
		return
	}
	w.WriteHeader(http.StatusMethodNotAllowed)
}
