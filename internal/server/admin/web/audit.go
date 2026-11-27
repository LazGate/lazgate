package web

import (
	"log/slog"
	"net/http"
	"strings"
	"time"

	"laz/internal/common/util"
	adminsvc "laz/internal/server/admin"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

func (a *App) auditLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if id := strings.TrimPrefix(r.URL.Path, a.webPrefix+"/api/v1/audit-logs/"); id != r.URL.Path {
		if id == "" || strings.Contains(id, "/") {
			w.WriteHeader(404)
			return
		}
		parsed, ok := httpx.ParseUUID(w, id)
		if !ok {
			return
		}
		item, err := a.store.GetAuditLog(parsed)
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		httpx.JSON(w, 200, map[string]any{"item": AuditLogs([]model.AuditLog{item})[0]})
		return
	}
	values := r.URL.Query()
	query := model.AuditQuery{Actor: values.Get("actor"), Action: values.Get("action"), EntityType: values.Get("entity_type"), Limit: 51}
	for key, target := range map[string]*util.UUID{"entity_id": &query.EntityID, "before_id": &query.BeforeID} {
		if raw := values.Get(key); raw != "" {
			id, ok := httpx.ParseUUID(w, raw)
			if !ok {
				return
			}
			*target = id
		}
	}
	for _, p := range []struct {
		key    string
		target *time.Time
	}{{"from", &query.From}, {"to", &query.To}, {"before_time", &query.BeforeTime}} {
		if raw := values.Get(p.key); raw != "" {
			stamp, err := time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				httpx.Error(w, 400, "Некорректный период аудита")
				return
			}
			*p.target = stamp.UTC()
		}
	}
	page, err := adminsvc.ReadAudit(a.store, query)
	if err != nil {
		httpx.Failure(w, err)
		return
	}
	items, more := page.Items, page.HasMore
	response := map[string]any{"items": AuditLogs(items), "has_more": more}
	if more {
		last := items[len(items)-1]
		response["next"] = map[string]string{"before_time": last.CreatedAt.UTC().Format(time.RFC3339Nano), "before_id": last.ID.String()}
	}
	httpx.JSON(w, http.StatusOK, response)
}

func (a *App) recordAudit(r *http.Request, event auditsvc.Event) {
	if a.audit == nil {
		return
	}
	if _, err := a.audit.Record(r.Context(), event); err != nil {
		slog.Error("audit write failed", "action", event.Action, "entity_id", event.EntityID, "error", err)
	}
}
