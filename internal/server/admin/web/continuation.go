package web

import (
	"context"
	"github.com/go-chi/chi/v5"
	"laz/internal/common/util"
	adminauth "laz/internal/server/admin"
	auditsvc "laz/internal/server/common/audit"
	httpx "laz/internal/server/common/web"
	"net/http"
	"strings"
)

func (a *App) continueOperation(w http.ResponseWriter, r *http.Request) {
	principal, ok := adminauth.Authorize(r.Context(), adminauth.PermissionNodesWrite)
	if !ok {
		httpx.Error(w, 403, "permission denied")
		return
	}
	id, ok := httpx.ParseUUID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	if a.operations == nil {
		httpx.Error(w, 503, "Operation journal unavailable")
		return
	}
	op, err := a.operations.GetOperation(r.Context(), id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if strings.HasPrefix(op.Kind, "release.") {
		if _, ok = adminauth.Authorize(r.Context(), adminauth.PermissionSettingsWrite); !ok {
			httpx.Error(w, 403, "permission denied")
			return
		}
	}
	var input struct {
		AttemptID *util.UUID `json:"attempt_id"`
	}
	if !httpx.DecodeStrict(w, r, &input) {
		return
	}
	// Legacy operations have no attempt yet. New operations require the journal's
	// exact version, including through the compatibility endpoints.
	if !op.AttemptID.IsZero() && (input.AttemptID == nil || *input.AttemptID != op.AttemptID) {
		httpx.Error(w, 409, "Попытка уже изменена; обновите журнал")
		return
	}
	control, ok := a.operations.(interface {
		ContinueOperation(context.Context, util.UUID, util.UUID, util.UUID) error
	})
	if !ok {
		httpx.Error(w, 503, "Operation continuation unavailable")
		return
	}
	if err = control.ContinueOperation(r.Context(), id, principal.IdentityID, op.AttemptID); err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "operations.continue", EntityType: "node_operation", EntityID: id, Details: map[string]any{"previous_attempt_id": op.AttemptID}})
	httpx.JSON(w, 202, map[string]any{"operation_id": id})
}
