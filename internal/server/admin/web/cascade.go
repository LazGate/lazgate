package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"laz/internal/common/util"
	"laz/internal/server/common/storageerrors"

	"github.com/go-chi/chi/v5"

	admin "laz/internal/server/admin"

	scenario "laz/internal/server/agent/cascade"

	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/preflight"
	"laz/internal/server/agent/provisioning"

	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"

	httpx "laz/internal/server/common/web"
	"net/http"
	"strings"
	"unicode/utf8"
)

type cascadeInput struct {
	Action string        `json:"action"`
	NodeID util.UUID     `json:"node_id"`
	Name   string        `json:"name"`
	Exit   util.UUID     `json:"exit_node_id"`
	Policy domain.Policy `json:"policy"`
}

func (a *App) cascades(w http.ResponseWriter, r *http.Request) {
	st, ok := a.store.(domain.Store)
	if !ok {
		httpx.Error(w, 503, "Cascade storage unavailable")
		return
	}
	state, err := st.CascadeState(r.Context())
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	raw := chi.URLParam(r, "id")
	if raw != "" {
		id, e := util.Parse(raw)
		if e != nil {
			httpx.Error(w, 400, "Invalid cascade ID")
			return
		}
		for _, m := range state.Memberships {
			if m.ID == id {
				a.cascade(w, r, m.NodeID, id)
				return
			}
		}
		httpx.StoreError(w, storageerrors.ErrNotFound)
		return
	}
	if r.Method == http.MethodPost {
		var input cascadeInput
		if !httpx.DecodeStrict(w, r, &input) {
			return
		}
		if input.Action != "apply" {
			httpx.Error(w, 400, "Invalid cascade action")
			return
		}
		for _, m := range state.Memberships {
			if m.NodeID == input.NodeID {
				httpx.Error(w, 409, "source already belongs to another cascade")
				return
			}
		}
		data, _ := json.Marshal(input)
		r.Body = http.NoBody
		r.Body = io.NopCloser(bytes.NewReader(data))
		a.cascade(w, r, input.NodeID, util.New())
		return
	}
	items := []map[string]any{}
	for _, m := range state.Memberships {
		source, e := a.store.GetNode(m.NodeID)
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		var exit model.Node
		for _, l := range state.Links {
			if l.ID == m.LinkID {
				exit, e = a.store.GetNode(l.ExitNodeID)
				break
			}
		}
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		item := map[string]any{"id": m.ID, "name": m.Name, "node": operations.PublicNode(source), "exit": operations.PublicNode(exit), "rules_count": len(m.Policy.Rules), "created_at_ms": m.CreatedAtMS, "updated_at_ms": m.UpdatedAtMS}
		if a.operations != nil {
			if op, e := a.operations.ActiveOperation(r.Context(), m.NodeID); e == nil {
				item["operation"] = map[string]any{"id": op.ID, "state": op.State}
			} else if !errors.Is(e, storageerrors.ErrNotFound) {
				httpx.StoreError(w, e)
				return
			}
		}
		items = append(items, item)
	}
	if journal, ok := a.operations.(interface {
		CascadeDraft(context.Context, util.UUID) (operations.CascadeUpdate, error)
	}); ok {
		ops, e := a.operations.ListActiveOperations(r.Context())
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		for _, op := range ops {
			if op.Kind != "cascade.update" || op.FinishedAtMS != 0 {
				continue
			}
			p, e := journal.CascadeDraft(r.Context(), op.ID)
			if e != nil {
				httpx.StoreError(w, e)
				return
			}
			found := false
			for _, m := range state.Memberships {
				if m.NodeID == p.NodeID {
					found = true
					break
				}
			}
			if found || p.Detach || p.Rotate {
				continue
			}
			source, e := a.store.GetNode(p.NodeID)
			if e != nil {
				continue
			}
			exit, e := a.store.GetNode(p.Plan.Link.ExitNodeID)
			if e != nil {
				continue
			}
			items = append(items, map[string]any{"id": p.CascadeID, "name": p.Name, "node": operations.PublicNode(source), "exit": operations.PublicNode(exit), "rules_count": len(p.Plan.Membership.Policy.Rules), "created_at_ms": op.StartedAtMS, "pending": true, "operation": map[string]any{"id": op.ID, "state": op.State}})
		}
	}
	httpx.JSON(w, 200, map[string]any{"items": items})
}

func (a *App) cascadeOptions(w http.ResponseWriter, r *http.Request) {
	if raw := r.URL.Query().Get("node_id"); raw != "" {
		id, e := util.Parse(raw)
		if e != nil {
			httpx.Error(w, 400, "Invalid node ID")
			return
		}
		a.cascade(w, r, id, util.UUID{})
		return
	}
	httpx.JSON(w, 200, map[string]any{"sources": a.cascadeSources(), "countries": provisioning.SupportedCountries()})
}

func (a *App) cascadeSources() []map[string]any {
	items := []map[string]any{}
	for _, n := range a.store.ListNodes() {
		if n.Status != model.StatusDeleted && (n.Type == model.NodeTypeNativeShoes || n.Type == model.NodeTypeNativeHy2 || n.Type == model.NodeTypeNativeAmneziaWG || n.Type == model.NodeTypeNativeMasque) {
			items = append(items, operations.PublicNode(n))
		}
	}
	return items
}

func (a *App) cascadeExits(ctx context.Context) map[util.UUID]bool {
	result := map[util.UUID]bool{}
	if st, ok := a.store.(domain.Store); ok {
		if state, e := st.CascadeState(ctx); e == nil {
			for _, l := range state.Links {
				result[l.ExitNodeID] = true
			}
		}
	}
	return result
}

func (a *App) cascade(w http.ResponseWriter, r *http.Request, id, cascadeID util.UUID) {
	st, ok := a.store.(domain.Store)
	if !ok {
		httpx.Error(w, 503, "Cascade storage unavailable")
		return
	}
	node, err := a.store.GetNode(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	state, err := st.CascadeState(r.Context())
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if r.Method == http.MethodGet {
		targets := []map[string]any{}
		for _, n := range a.store.ListNodes() {
			if n.ID != id && (n.Status == model.StatusActive || n.Status == model.StatusMaintenance) && domain.Compatible(node.Type, n.Type) {
				targets = append(targets, operations.PublicNode(n))
			}
		}
		var member *domain.Membership
		var link *domain.Link
		var members []util.UUID
		for _, m := range state.Memberships {
			if m.NodeID == id {
				copy := m
				member = &copy
			}
		}
		if member != nil {
			for _, l := range state.Links {
				if l.ID == member.LinkID {
					copy := l
					link = &copy
				}
			}
			for _, m := range state.Memberships {
				if m.LinkID == member.LinkID {
					members = append(members, m.NodeID)
				}
			}
		}
		response := map[string]any{"sources": a.cascadeSources(), "node": operations.PublicNode(node), "targets": targets, "membership": member, "link": link, "members": members, "countries": provisioning.SupportedCountries()}
		if a.operations != nil {
			op, e := a.operations.ActiveOperation(r.Context(), id)
			if e == nil {
				response["operation"] = map[string]any{"id": op.ID, "state": op.State}
			} else if !errors.Is(e, storageerrors.ErrNotFound) {
				httpx.StoreError(w, e)
				return
			}
		}
		if raw := r.URL.Query().Get("retry"); raw != "" {
			opID, e := util.Parse(raw)
			if e != nil {
				httpx.Error(w, 400, "Invalid operation ID")
				return
			}
			if journal, ok := a.operations.(interface {
				CascadeDraft(context.Context, util.UUID) (operations.CascadeUpdate, error)
			}); ok {
				p, e := journal.CascadeDraft(r.Context(), opID)
				if e != nil || p.NodeID != id {
					httpx.Error(w, 404, "Operation unavailable")
					return
				}
				response["draft"] = map[string]any{"name": p.Name, "id": p.CascadeID, "exit_node_id": p.Plan.Link.ExitNodeID, "policy": p.Plan.Membership.Policy}
			}
		}
		if raw := r.URL.Query().Get("continuation"); raw != "" {
			opID, e := util.Parse(raw)
			if e != nil {
				httpx.Error(w, 400, "Invalid operation ID")
				return
			}
			op, e := a.operations.GetOperation(r.Context(), opID)
			if e != nil || op.NodeID != id || !op.Continuation.Available {
				httpx.Error(w, 409, "Operation cannot be edited")
				return
			}
			delete(response, "operation")
			response["attempt_id"] = op.AttemptID
		}
		httpx.JSON(w, 200, response)
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST")
		w.WriteHeader(405)
		return
	}
	var input cascadeInput
	if !httpx.DecodeStrict(w, r, &input) {
		return
	}
	if input.Action != "apply" && input.Action != "detach" && input.Action != "rotate" {
		httpx.Error(w, 400, "Invalid cascade action")
		return
	}
	if raw := r.URL.Query().Get("continuation"); raw != "" {
		opID, ok := httpx.ParseUUID(w, raw)
		if !ok {
			return
		}
		attempt, ok := httpx.ParseUUID(w, r.URL.Query().Get("attempt_id"))
		if !ok {
			return
		}
		if input.Action != "apply" {
			httpx.Error(w, 400, "Only input editing is allowed here")
			return
		}
		policy, e := domain.Normalize(input.Policy, node.Type, scenario.Countries())
		if e != nil {
			httpx.Error(w, 400, e.Error())
			return
		}
		if r.URL.Query().Get("check") == "1" {
			httpx.JSON(w, 200, map[string]any{"ok": true, "checks": []any{}})
			return
		}
		control, ok := a.operations.(interface {
			EditCascadeInput(context.Context, util.UUID, util.UUID, operations.CascadeUpdate) error
		})
		if !ok {
			httpx.Error(w, 503, "Cascade input unavailable")
			return
		}
		candidate := operations.CascadeUpdate{NodeID: id, Name: input.Name, Plan: domain.Plan{Link: domain.Link{ExitNodeID: input.Exit}, Membership: domain.Membership{Policy: policy}}}
		if e = control.EditCascadeInput(r.Context(), opID, attempt, candidate); e != nil {
			httpx.Error(w, 409, e.Error())
			return
		}
		a.recordAudit(r, auditsvc.Event{Action: "nodes.cascade.settings", EntityType: "node_operation", EntityID: opID})
		httpx.JSON(w, 200, map[string]any{"operation_id": opID})
		return
	}
	if r.URL.Query().Get("check") == "1" {
		if input.Action != "apply" {
			httpx.Error(w, 400, "Invalid cascade action")
			return
		}
		service := preflight.Service{Store: a.store}
		if a.settingsCheck != nil {
			service = *a.settingsCheck
		}
		httpx.JSON(w, 200, service.CheckCascade(r.Context(), id, input.Exit, input.Policy))
		return
	}
	if a.lifecycle != nil {
		a.lifecycle.Mu.Lock()
		defer a.lifecycle.Mu.Unlock()
	}
	node, err = a.store.GetNode(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if !a.allowNodeChange(w, r, id) {
		return
	}
	if input.Action == "apply" {
		input.Name = strings.TrimSpace(input.Name)
		if input.Name == "" || utf8.RuneCountInString(input.Name) > 100 {
			httpx.Error(w, 400, "Укажите название каскада: от 1 до 100 символов")
			return
		}
		if !input.NodeID.IsZero() && input.NodeID != id {
			httpx.Error(w, 400, "Входной сервер существующего каскада нельзя изменить")
			return
		}
		input.Policy, err = domain.Normalize(input.Policy, node.Type, scenario.Countries())
		if err != nil {
			httpx.Error(w, 400, err.Error())
			return
		}
		exit, e := a.store.GetNode(input.Exit)
		if e != nil || (exit.Status != model.StatusActive && exit.Status != model.StatusMaintenance) || !domain.Compatible(node.Type, exit.Type) || exit.ID == id {
			httpx.Error(w, 400, "Invalid cascade exit")
			return
		}
	}
	principal, _ := admin.PrincipalFromContext(r.Context())
	if node.Status == model.StatusMaintenance && input.Action == "apply" {
		plan, e := state.Attach(id, input.Exit, input.Policy, scenario.Countries())
		if e != nil {
			httpx.Error(w, 400, e.Error())
			return
		}
		if plan.CreateLink {
			httpx.Error(w, 409, "Новый каскад требует проверки серверов. Верните сервер в работу")
			return
		}
	}
	if input.Action != "apply" {
		input.Exit = util.UUID{}
	}
	p := scenario.NewRequest(id, input.Exit, principal.IdentityID, input.Policy, input.Action)
	p.CascadeID = cascadeID
	p.Name = input.Name
	op := operations.Operation{ID: p.OperationID, NodeID: id, NodeName: node.Name, Kind: "cascade.update"}
	state, err = st.CascadeState(r.Context())
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	op.LockNodeIDs = state.OperationNodes(id, input.Exit)
	if !a.startOperation(w, r, op, "node:"+id.String(), p.Message(operations.CascadePrepare)) {
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "nodes.cascade." + input.Action, EntityType: "node", EntityID: id, Details: map[string]any{"operation_id": p.OperationID}})
	httpx.JSON(w, 202, map[string]any{"operation_id": p.OperationID})
}
