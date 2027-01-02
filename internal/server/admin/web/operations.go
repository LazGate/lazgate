package web

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	agentnetwork "laz/internal/server/agent/network"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/storageerrors"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"

	"github.com/go-chi/chi/v5"

	adminauth "laz/internal/server/admin"

	cascade "laz/internal/server/agent/common/cascade"

	hysteriasettings "laz/internal/server/agent/hysteria/settings"

	workqueue "laz/internal/server/agent/operations"

	auditsvc "laz/internal/server/common/audit"

	eventsvc "laz/internal/server/common/events"
	"laz/internal/server/common/model"

	httpx "laz/internal/server/common/web"

	store "laz/internal/server/storage"
)

func (a *App) publish(ctx context.Context, event model.Event) model.Event {
	if a.events == nil {
		return event
	}
	if event.Topic == "" {
		principal, ok := adminauth.PrincipalFromContext(ctx)
		if !ok || principal.IdentityID.IsZero() {
			slog.Error("event has no initiating administrator", "type", event.Type)
			return event
		}
		event.Topic = eventsvc.AdminTopic(principal.IdentityID)
	}
	saved, err := a.events.Publish(ctx, event)
	if err != nil {
		slog.Error("publish admin event failed", "type", event.Type, "error", err)
	}
	return saved
}

func jsonString(value any) string {
	raw, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func (a *App) startOperation(w http.ResponseWriter, r *http.Request, op workqueue.Operation, lock string, msg queue.Message) bool {
	if a.operations == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "Журнал операций недоступен")
		return false
	}
	principal, _ := adminauth.PrincipalFromContext(r.Context())
	op.Initiator = principal.IdentityID
	if err := a.operations.StartOperation(r.Context(), op, lock, msg); err != nil {
		if errors.Is(err, workqueue.ErrOperationBusy) {
			httpx.Error(w, http.StatusConflict, "На сервере уже выполняется операция")
		} else {
			httpx.PrivateError(w, http.StatusInternalServerError, "Не удалось запустить операцию", err)
		}
		return false
	}
	return true
}

func (a *App) reserveInstall(w http.ResponseWriter, r *http.Request, op workqueue.Operation, host string, input any) bool {
	addr, err := netip.ParseAddr(strings.TrimSpace(host))
	if err != nil || addr.Zone() != "" {
		httpx.Error(w, http.StatusBadRequest, "Укажите IP-адрес сервера")
		return false
	}
	if a.operations == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "Журнал операций недоступен")
		return false
	}
	principal, _ := adminauth.PrincipalFromContext(r.Context())
	op.Initiator = principal.IdentityID
	op.AdmissionConfiguration, err = installationReview(input)
	if err != nil {
		httpx.PrivateError(w, 500, "Invalid installation configuration", err)
		return false
	}
	err = a.operations.ReserveBootstrap(r.Context(), op, "host:"+addr.Unmap().String())
	if errors.Is(err, workqueue.ErrOperationBusy) {
		httpx.Error(w, http.StatusConflict, "На этом IP уже выполняется установка")
		return false
	}
	if err != nil {
		httpx.PrivateError(w, http.StatusInternalServerError, "Не удалось создать операцию", err)
		return false
	}
	return true
}

func (a *App) scheduleSettings(w http.ResponseWriter, r *http.Request, node model.Node, payload workqueue.SettingsUpdate) {
	if target := r.URL.Query().Get("continuation"); target != "" {
		id, ok := httpx.ParseUUID(w, target)
		if !ok {
			return
		}
		attempt, ok := httpx.ParseUUID(w, r.URL.Query().Get("attempt_id"))
		if !ok {
			return
		}
		control, ok := a.operations.(interface {
			EditSettingsInput(context.Context, util.UUID, util.UUID, workqueue.SettingsUpdate) error
		})
		if !ok {
			httpx.Error(w, 503, "Settings input unavailable")
			return
		}
		payload.NodeID = node.ID
		if r.Method == http.MethodPost {
			httpx.JSON(w, 200, map[string]any{"ok": true, "checks": []any{}})
			return
		}
		if err := control.EditSettingsInput(r.Context(), id, attempt, payload); err != nil {
			httpx.Error(w, 409, err.Error())
			return
		}
		a.recordAudit(r, auditsvc.Event{Action: "nodes.operation.settings", EntityType: "node_operation", EntityID: id})
		httpx.JSON(w, 200, map[string]any{"operation_id": id})
		return
	}
	preview := r.Method == http.MethodPost && payload.AddressChange == nil
	if !preview {
		a.nodeOperationMu.Lock()
		defer a.nodeOperationMu.Unlock()
	}
	payload.NodeID = node.ID
	if a.lifecycle != nil {
		a.lifecycle.Mu.Lock()
		defer a.lifecycle.Mu.Unlock()
		fresh, err := a.store.GetNode(node.ID)
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		node = fresh
		if node.Status == model.StatusMaintenance {
			if payload.AddressChange != nil {
				httpx.Error(w, 409, "Изменение IP доступно только для активного сервера")
				return
			}
			if preview {
				httpx.JSON(w, 200, map[string]any{"ok": true, "checks": []map[string]string{{"id": "saved", "status": "success", "title": "Настройки проверены. Применение отложено до возвращения в работу"}}})
				return
			}
			reason, err := a.lifecycle.Settings.Publish(payload)
			if err != nil {
				httpx.StoreError(w, err)
				return
			}
			if reason != "" {
				httpx.Error(w, 400, reason)
				return
			}
			a.recordAudit(r, auditsvc.Event{Action: "nodes.settings.saved", EntityType: "node", EntityID: node.ID})
			httpx.JSON(w, 200, map[string]bool{"saved": true})
			return
		}
	}
	var related []util.UUID
	if st, ok := a.store.(cascade.Store); ok {
		state, e := st.CascadeState(r.Context())
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		related = state.RelatedNodes(node.ID)
	}
	if !a.allowNodeCommand(w, r, node.ID) {
		return
	}
	payload.OperationID = store.NewID("op")
	payload.NodeID = node.ID
	principal, _ := adminauth.PrincipalFromContext(r.Context())
	payload.Initiator = principal.IdentityID
	kind := "hysteria2.update"
	if payload.Shoes != nil {
		kind = "shoes.update"
	}
	if payload.Masque != nil {
		kind = "masque.update"
	}
	if payload.Amnezia != nil {
		kind = "amneziawg.update"
	}
	if payload.AddressChange != nil {
		kind = strings.TrimSuffix(kind, ".update") + ".addresses.update"
	}
	op := workqueue.Operation{ID: payload.OperationID, NodeID: node.ID, NodeName: node.Name, Kind: kind, LockNodeIDs: related}
	first := workqueue.SettingsCheck
	if payload.AddressChange != nil {
		first = workqueue.SettingsNetwork
	}
	if payload.Network != nil {
		previousEndpoint := ""
		if payload.PreviousShoes != nil {
			previousEndpoint = payload.PreviousShoes.EndpointHost
		}
		if payload.PreviousMasque != nil {
			previousEndpoint = payload.PreviousMasque.EndpointHost
		}
		if payload.PreviousAmnezia != nil {
			previousEndpoint = payload.PreviousAmnezia.EndpointHost
		}
		if payload.PreviousHysteria != nil {
			previousEndpoint = payload.PreviousHysteria.EndpointHost
		}
		var err error
		payload.PreviousDDNS, err = a.networkDNS().Current(r.Context(), node.ID, previousEndpoint)
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		if source, ok := a.store.(provisioning.NetworkSettingsStore); ok {
			enabled := payload.PreviousShoes != nil && payload.PreviousShoes.UseIPv6 || payload.PreviousMasque != nil && payload.PreviousMasque.OutgoingIPv6 || payload.PreviousAmnezia != nil && payload.PreviousAmnezia.OutgoingIPv6 || payload.PreviousHysteria != nil && hysteriasettings.OutgoingIPv6Enabled(*payload.PreviousHysteria)
			payload.PreviousNetwork, err = agentnetwork.View(r.Context(), source, a.networkDNS(), node.ID, previousEndpoint, enabled)
			if err != nil {
				httpx.StoreError(w, err)
				return
			}
		}
		endpoint := ""
		if payload.Shoes != nil {
			endpoint = payload.Shoes.EndpointHost
		}
		if payload.Masque != nil {
			endpoint = payload.Masque.EndpointHost
		}
		if payload.Amnezia != nil {
			endpoint = payload.Amnezia.EndpointHost
		}
		if payload.Hysteria != nil {
			endpoint = payload.Hysteria.EndpointHost
		}
		if payload.PreviousDDNS != nil && payload.Network.DDNS == nil && strings.EqualFold(endpoint, previousEndpoint) {
			httpx.Error(w, 400, "Укажите другой публичный адрес перед отключением DDNS")
			return
		}
	}
	if preview {
		if a.settingsCheck == nil {
			httpx.Error(w, 503, "Проверка настроек недоступна")
			return
		}
		httpx.JSON(w, 200, a.settingsCheck.Execute(r.Context(), payload))
		return
	}
	if !a.startOperation(w, r, op, "node:"+node.ID.String(), payload.Message(first)) {
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "nodes.settings.update", EntityType: "node", EntityID: node.ID, Details: map[string]any{"operation_id": op.ID}})
	httpx.JSON(w, http.StatusAccepted, map[string]any{"operation_id": op.ID})
}

func (a *App) allowNodeCommand(w http.ResponseWriter, r *http.Request, nodeID util.UUID) bool {
	node, err := a.store.GetNode(nodeID)
	if err != nil {
		httpx.StoreError(w, err)
		return false
	}
	if node.Status == model.StatusMaintenance || node.Status == model.StatusResuming {
		httpx.Error(w, http.StatusConflict, "Команда недоступна: сервер находится на обслуживании или возвращается в работу")
		return false
	}
	return a.allowNodeChange(w, r, nodeID)
}

func (a *App) allowNodeChange(w http.ResponseWriter, r *http.Request, nodeID util.UUID) bool {
	node, err := a.store.GetNode(nodeID)
	if err != nil {
		httpx.StoreError(w, err)
		return false
	}
	if node.Status == model.StatusResuming {
		httpx.Error(w, 409, "Команда недоступна: сервер находится на обслуживании или возвращается в работу")
		return false
	}
	if a.operations == nil {
		return true
	}
	active, activeErr := a.operations.ActiveOperation(r.Context(), nodeID)
	err = activeErr
	if err == nil && active.Kind == "release.vps" && active.State == "failed" && r.Method == http.MethodPost && (strings.HasSuffix(r.URL.Path, "/cleanup-vps") || strings.HasSuffix(r.URL.Path, "/remove-vpn")) {
		return true
	}
	if errors.Is(err, storageerrors.ErrNotFound) {
		return true
	}
	if err != nil {
		httpx.StoreError(w, err)
	} else {
		httpx.Error(w, http.StatusConflict, "На сервере выполняется операция")
	}
	return false
}

func (a *App) listNodeOperations(w http.ResponseWriter, r *http.Request) {
	var nodeID util.UUID
	if raw := r.URL.Query().Get("node_id"); raw != "" {
		var ok bool
		nodeID, ok = httpx.ParseUUID(w, raw)
		if !ok {
			return
		}
	}
	if a.operations == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "Журнал операций недоступен")
		return
	}
	var ops []workqueue.Operation
	var err error
	if r.URL.Query().Get("kind") == "release" && nodeID.IsZero() {
		ops, err = a.operations.ListReleaseOperations(r.Context())
	} else {
		ops, err = a.operations.ListOperations(r.Context(), nodeID)
	}
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, ops)
}

func (a *App) getNodeOperation(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ParseUUID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	if a.operations == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "Журнал операций недоступен")
		return
	}
	op, err := a.operations.GetOperation(r.Context(), id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if raw := r.URL.Query().Get("attempt_id"); raw != "" {
		attemptID, ok := httpx.ParseUUID(w, raw)
		if !ok {
			return
		}
		for _, attempt := range op.Attempts {
			if attempt.ID == attemptID {
				w.Header().Set("Cache-Control", "no-store")
				httpx.JSON(w, 200, attempt)
				return
			}
		}
		httpx.Error(w, 404, "Attempt not found")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if op.Kind == "cascade.update" || op.Kind == "cascade.reinstall" {
		if st, ok := a.store.(cascade.Store); ok {
			state, e := st.CascadeState(r.Context())
			if e != nil {
				httpx.StoreError(w, e)
				return
			}
			for _, m := range state.Memberships {
				if m.NodeID == op.NodeID {
					op.CascadeID = m.ID
					break
				}
			}
		}
	}
	if (op.Kind == "cascade.update" || op.Kind == "cascade.reinstall") && op.Continuation.Available {
		op.InputSettingsURL = "/cascades/new?node_id=" + op.NodeID.String() + "&continuation=" + op.ID.String()
		if !op.CascadeID.IsZero() {
			op.InputSettingsURL = "/cascades/" + op.CascadeID.String() + "/edit?continuation=" + op.ID.String()
		}
	}
	if (strings.HasSuffix(op.Kind, ".install") || strings.HasSuffix(op.Kind, ".reinstall") && op.Kind != "cascade.reinstall") && op.Continuation.Available {
		protocol := map[string]string{"hysteria2.install": "hysteria", "amneziawg.install": "amnezia", "masque.install": "masque", "shoes.install": "shoes"}[strings.Replace(op.Kind, ".reinstall", ".install", 1)]
		if protocol != "" {
			op.InputSettingsURL = "/nodes/install/" + protocol + "?installation=" + op.ID.String()
		}

	}
	httpx.JSON(w, http.StatusOK, op)
}

func (a *App) getOperationDraft(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ParseUUID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	nodeID, ok := httpx.ParseUUID(w, r.URL.Query().Get("node_id"))
	if !ok {
		return
	}
	if _, ok := adminauth.Authorize(r.Context(), adminauth.PermissionNodesWrite); !ok {
		httpx.Error(w, http.StatusForbidden, "permission denied")
		return
	}
	if a.operations == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "Журнал операций недоступен")
		return
	}
	draft, err := a.operations.OperationDraft(r.Context(), id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if draft.NodeID != nodeID {
		httpx.StoreError(w, storageerrors.ErrNotFound)
		return
	}
	if draft.Amnezia != nil {
		writeNetworkView(w, AmneziaSettingsItem(*draft.Amnezia), draft.Network)
		return
	}
	if draft.Shoes != nil {
		view, e := shoesSettingsView(*draft.Shoes)
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		writeNetworkView(w, view, draft.Network)
		return
	}
	if draft.Masque != nil {
		view, e := masqueSettingsView(*draft.Masque)
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		writeNetworkView(w, view, draft.Network)
		return
	}
	if draft.Hysteria == nil {
		httpx.StoreError(w, storageerrors.ErrNotFound)
		return
	}
	view, err := hysteriasettings.Public(a.store, *draft.Hysteria)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	writeNetworkView(w, view, draft.Network)
}

func (a *App) retryOperationRollback(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ParseUUID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	if a.operations == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "Журнал операций недоступен")
		return
	}
	var err error
	if journal, ok := a.operations.(interface {
		RetryRollbackAs(context.Context, util.UUID, util.UUID) error
	}); ok {
		principal, _ := adminauth.PrincipalFromContext(r.Context())
		err = journal.RetryRollbackAs(r.Context(), id, principal.IdentityID)
	} else {
		err = a.operations.RetryRollback(r.Context(), id)
	}
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	httpx.JSON(w, http.StatusAccepted, map[string]string{"status": "restoring"})
}
