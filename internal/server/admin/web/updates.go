package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"time"

	"laz/internal/common/util"
	adminauth "laz/internal/server/admin"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/updates"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

func (a *App) releaseUpdates(w http.ResponseWriter, r *http.Request) {
	principal, ok := adminauth.Authorize(r.Context(), adminauth.PermissionAdminRead)
	if !ok {
		httpx.Error(w, 403, "permission denied")
		return
	}
	manage := adminauth.HasPermission(principal, adminauth.PermissionNodesWrite) && adminauth.HasPermission(principal, adminauth.PermissionSettingsWrite)
	summary := r.Method == http.MethodGet && !r.URL.Query().Has("inspect") && (!manage || r.URL.Query().Has("summary"))
	if !summary && !manage {
		httpx.Error(w, 403, "permission denied")
		return
	}
	if a.updates == nil || a.updates.Catalog == nil {
		httpx.Error(w, 503, "Updates are unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		cat, e := a.updates.SavedCatalog(r.Context())
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		if summary {
			httpx.JSON(w, 200, map[string]any{"catalog": map[string]any{"checked_ms": cat.CheckedMS, "check_failed": cat.Error != "", "panel": cat.Panel}})
			return
		}
		if id := r.URL.Query().Get("inspect"); id != "" {
			var node util.UUID
			if id != "panel" {
				node, e = util.Parse(id)
				if e != nil {
					httpx.Error(w, 400, "Invalid node")
					return
				}
			}
			httpx.JSON(w, 200, a.updates.Inspect(r.Context(), node, cat))
			return
		}
		var nodes []map[string]any
		registered, err := a.updates.Store.ListNodesChecked()
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		for _, n := range registered {
			if n.Status != model.StatusDeleted {
				nodes = append(nodes, map[string]any{"id": n.ID, "name": n.Name})
			}
		}
		versions := []string{}
		for _, r := range cat.Releases {
			versions = append(versions, r.Version)
		}
		httpx.JSON(w, 200, map[string]any{"catalog": cat, "nodes": nodes, "releases": versions})
		return
	}
	if r.Method == http.MethodPost && r.URL.Query().Has("check") {
		if err := a.updates.CheckNow(r.Context()); err != nil {
			httpx.Error(w, http.StatusServiceUnavailable, "Release catalog check failed")
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]bool{"checked": true})
		return
	}
	var input struct {
		updateChoice
		Targets []updateChoice `json:"targets"`
		Ceiling string         `json:"panel_version"`
		Apply   bool           `json:"apply"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxUpdateRequestBytes))
	d.DisallowUnknownFields()
	if e := d.Decode(&input); e != nil {
		httpx.Error(w, 400, "Invalid update request")
		return
	}
	legacy := input.Targets == nil
	if legacy {
		input.Targets = []updateChoice{input.updateChoice}
		input.Apply = input.Plan != nil
	}
	if len(input.Targets) == 0 {
		httpx.Error(w, 400, "No update targets")
		return
	}
	items, err := a.reviewUpdates(r.Context(), input.Targets, input.Apply, input.Ceiling, principal.IdentityID)
	if err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	plans := make([]updates.Plan, 0, len(items))
	ids := make([]util.UUID, 0, len(items))
	for _, item := range items {
		plans = append(plans, item.Update.Plan)
		ids = append(ids, item.Op.ID)
	}
	if !input.Apply {
		for i := range plans {
			input.Targets[i].Plan = &plans[i]
		}
		var body []byte
		if legacy {
			body, err = json.Marshal(input.Targets[0])
		} else {
			body, err = json.Marshal(struct {
				Apply   bool           `json:"apply"`
				Ceiling string         `json:"panel_version,omitempty"`
				Targets []updateChoice `json:"targets"`
			}{true, input.Ceiling, input.Targets})
		}
		if err != nil || len(body) > maxUpdateRequestBytes {
			httpx.Error(w, 409, "Combined update plan exceeds the request size limit")
			return
		}
		if legacy {
			httpx.JSON(w, 200, plans[0])
		} else {
			httpx.JSON(w, 200, plans)
		}
		return
	}
	journal, ok := a.operations.(interface {
		StartReleaseOperations(context.Context, []operations.ReleaseOperation) error
	})
	if !ok {
		httpx.Error(w, 503, "Release journal unavailable")
		return
	}
	if err = journal.StartReleaseOperations(r.Context(), items); err != nil {
		httpx.Error(w, 409, "Could not reserve all reviewed targets")
		return
	}
	for _, p := range plans {
		a.recordAudit(r, auditsvc.Event{Action: "release.update", EntityType: "node_operation", EntityID: p.ID, Details: map[string]any{"release": p.Release.Version, "host_id": p.Inventory.HostID, "enable_ufw": p.Firewall != nil}})
	}
	httpx.JSON(w, 202, map[string]any{"operation_id": ids[0], "operations": ids})
}

const maxUpdateRequestBytes = 32 << 20

type updateChoice struct {
	EnableUFW bool          `json:"enable_ufw,omitempty"`
	NodeID    util.UUID     `json:"node_id"`
	Version   string        `json:"version"`
	Plan      *updates.Plan `json:"plan,omitempty"`
}

func (a *App) reviewUpdates(ctx context.Context, choices []updateChoice, apply bool, ceiling string, admin util.UUID) ([]operations.ReleaseOperation, error) {
	var panel string
	var dependency, panelHost util.UUID
	hosts := map[util.UUID]bool{}
	var items []operations.ReleaseOperation
	for i, c := range choices {
		if c.NodeID.IsZero() && i != 0 {
			return nil, errors.New("panel must be the first target")
		}
		var plan updates.Plan
		var err error
		if ceiling != "" {
			if len(choices) != 1 || c.NodeID.IsZero() {
				return nil, errors.New("panel ceiling applies only to a single server")
			}
			plan, err = a.updates.PrepareSingle(ctx, c.NodeID, c.Version, ceiling)
		} else {
			plan, err = a.updates.PrepareFor(ctx, c.NodeID, c.Version, panel)
		}
		if err != nil {
			return nil, err
		}
		if err := a.updates.ReviewFirewall(ctx, c.NodeID, &plan, c.EnableUFW); err != nil {
			return nil, err
		}
		if apply && plan.Firewall != nil && len(plan.Firewall.Blockers) > 0 {
			return nil, errors.New(plan.Firewall.Blockers[0])
		}
		if !c.NodeID.IsZero() && panelHost == plan.Inventory.HostID && choices[0].EnableUFW {
			return nil, errors.New("Select UFW activation on the VPS update that follows the panel update.")
		}
		if !c.NodeID.IsZero() && hosts[plan.Inventory.HostID] {
			return nil, errors.New("duplicate physical host")
		}
		if !c.NodeID.IsZero() {
			hosts[plan.Inventory.HostID] = true
		}
		if apply {
			if c.Plan == nil || c.Plan.ID.IsZero() {
				return nil, errors.New("missing reviewed plan")
			}
			plan.ID = c.Plan.ID
			if !reflect.DeepEqual(plan, *c.Plan) {
				return nil, errors.New("host state changed; review a new plan")
			}
		}
		base, err := a.updates.Source.URL(plan.Release.Version)
		if err != nil {
			return nil, err
		}
		p := operations.ReleaseUpdate{ExecutorVersion: 2, CoLocated: !c.NodeID.IsZero() && panelHost == plan.Inventory.HostID, Ceiling: ceiling, PanelOperation: dependency, PanelVersion: panel, OperationID: plan.ID, NodeID: c.NodeID, Plan: plan, Base: base, StartedAt: time.Now()}
		op := operations.Operation{ID: plan.ID, NodeID: c.NodeID, Initiator: admin, LockNodeIDs: plan.NodeIDs}
		if c.NodeID.IsZero() {
			op.Kind = "release.lazgate"
			op.NodeID = plan.ID
			op.NodeName = a.appName
			if a.applicationSettings != nil {
				settings, err := a.applicationSettings.Get()
				if err != nil {
					return nil, err
				}
				op.NodeName = settings.Name
			}
			panelHost = plan.Inventory.HostID
			panel = plan.Release.Version
			dependency = plan.ID
		} else {
			op.Kind = "release.vps"
			n, err := a.store.GetNode(c.NodeID)
			if err != nil {
				return nil, fmt.Errorf("selected node: %w", err)
			}
			op.NodeName = n.Name
		}
		items = append(items, operations.ReleaseOperation{Op: op, Update: p})
	}
	return items, nil
}
