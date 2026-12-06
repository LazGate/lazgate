package web

import (
	"encoding/json"
	"net/http"
	"reflect"
	"time"

	"laz/internal/common/util"
	adminauth "laz/internal/server/admin"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/updates"
	auditsvc "laz/internal/server/common/audit"
	httpx "laz/internal/server/common/web"
)

func (a *App) releaseUpdates(w http.ResponseWriter, r *http.Request) {
	// Plans expose host details and launch uses stored management credentials.
	principal, ok := adminauth.Authorize(r.Context(), adminauth.PermissionNodesWrite)
	if !ok {
		httpx.Error(w, 403, "permission denied")
		return
	}
	if _, ok := adminauth.Authorize(r.Context(), adminauth.PermissionSettingsWrite); !ok {
		httpx.Error(w, 403, "permission denied")
		return
	}
	if a.updates == nil {
		httpx.Error(w, 503, "Updates are unavailable")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodGet {
		releases, e := a.updates.Source.Available(r.Context())
		if e != nil {
			httpx.Error(w, 502, e.Error())
			return
		}
		httpx.JSON(w, 200, map[string]any{"releases": releases})
		return
	}
	var input struct {
		NodeID  util.UUID     `json:"node_id"`
		Version string        `json:"version"`
		Plan    *updates.Plan `json:"plan,omitempty"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20))
	d.DisallowUnknownFields()
	if e := d.Decode(&input); e != nil {
		httpx.Error(w, 400, "Invalid update request")
		return
	}
	plan, e := a.updates.Prepare(r.Context(), input.NodeID, input.Version)
	if e != nil {
		httpx.Error(w, 409, e.Error())
		return
	}
	if input.Plan == nil {
		httpx.JSON(w, 200, plan)
		return
	}
	plan.ID = input.Plan.ID
	if plan.ID.IsZero() || !reflect.DeepEqual(plan, *input.Plan) {
		httpx.Error(w, 409, "Plan or host state changed; prepare and review a new plan")
		return
	}
	base, e := a.updates.Source.URL(plan.Release.Version)
	if e != nil {
		httpx.Error(w, 409, e.Error())
		return
	}
	name := "VPS " + plan.Inventory.HostID.String()
	kind := "release.vps"
	node := input.NodeID
	if node.IsZero() {
		name = "LazGate"
		kind = "release.lazgate"
		node = plan.ID
	}
	p := operations.ReleaseUpdate{ExecutorVersion: 2, OperationID: plan.ID, NodeID: input.NodeID, Plan: plan, Base: base, StartedAt: time.Now()}
	op := operations.Operation{ID: plan.ID, NodeID: node, NodeName: name, Kind: kind, Initiator: principal.IdentityID, LockNodeIDs: plan.NodeIDs}
	if !a.startOperation(w, r, op, "release-host:"+plan.Inventory.HostID.String(), p.Message(operations.ReleaseLaunch)) {
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "release.update", EntityType: "node_operation", EntityID: plan.ID, Details: map[string]any{"release": plan.Release.Version, "host_id": plan.Inventory.HostID}})
	httpx.JSON(w, 202, map[string]any{"operation_id": plan.ID})
}
