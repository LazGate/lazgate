package web

import (
	"context"
	"encoding/json"
	auditsvc "laz/internal/server/common/audit"
	"net"
	"net/http"
	"strings"

	"laz/internal/common/util"
	admin "laz/internal/server/admin"
	agentnetwork "laz/internal/server/agent/network"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/ddns"
	httpx "laz/internal/server/common/web"
)

// Edit the reserved operation itself; admission and the expected attempt are
// checked again transactionally by EditSettingsInput before saving.
func (a *App) addressContinuation(w http.ResponseWriter, r *http.Request, node util.UUID) {
	if _, ok := admin.Authorize(r.Context(), admin.PermissionNodesWrite); !ok {
		httpx.Error(w, 403, "permission denied")
		return
	}
	id, ok := httpx.ParseUUID(w, r.URL.Query().Get("continuation"))
	if !ok {
		return
	}
	st, ok := a.operations.(installationInputStore)
	if !ok {
		httpx.Error(w, 503, "Operation input unavailable")
		return
	}
	op, m, err := st.InstallationInput(r.Context(), id)
	if err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	if op.State != "failed" && op.State != "expired" && op.State != "cancelled" {
		httpx.Error(w, 409, "Остановите операцию перед изменением адресов")
		return
	}
	var p operations.SettingsUpdate
	if err = json.Unmarshal(m.Payload, &p); err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	if op.NodeID != node || p.NodeID != node || !strings.Contains(op.Kind, ".addresses.") || p.AddressChange == nil || p.Network == nil {
		httpx.Error(w, 409, "Операция смены адресов не найдена")
		return
	}
	if m.Type != operations.SettingsCheck && m.Type != operations.SettingsNetwork && m.Type != operations.SettingsDNS {
		httpx.Error(w, 409, "Адреса уже использованы завершённым этапом; их нельзя изменить в этой попытке")
		return
	}
	change := p.AddressChange
	if r.Method == http.MethodGet {
		httpx.JSON(w, 200, map[string]any{"attempt_id": op.AttemptID, "endpoint": change.Endpoint, "ip_mode": change.IPMode, "ipv4": change.IPv4, "ipv6": change.IPv6, "input_ipv4": change.IPv4, "input_ipv6": change.IPv6, "ddns": p.Network.DDNS != nil, "automatic_domain": agentnetwork.AutomaticDomain(change.Endpoint), "direct_ip": net.ParseIP(change.Endpoint) != nil, "outgoing_ipv6": p.Network.OutgoingIPv6, "client_config_may_change": true})
		return
	}
	attempt, ok := httpx.ParseUUID(w, r.URL.Query().Get("attempt_id"))
	if !ok {
		return
	}
	var in addressInput
	if !httpx.DecodeStrict(w, r, &in) {
		return
	}
	addresses := ddns.Installation{IPMode: change.IPMode, IPv4: in.IPv4, IPv6: in.IPv6}
	if change.IPMode == "v4" && in.IPv6 != "" || change.IPMode == "v6" && in.IPv4 != "" {
		httpx.Error(w, 400, "Смена IP не меняет выбранный тип адресов")
		return
	}
	if err = addresses.ValidateAddresses(); err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	change.IPv4, change.IPv6 = in.IPv4, in.IPv6
	change.Resolved = nil
	if binding := p.Network.DDNS; binding != nil {
		binding.IPv4, binding.IPv6 = in.IPv4, in.IPv6
	}
	control, ok := a.operations.(interface {
		EditSettingsInput(context.Context, util.UUID, util.UUID, operations.SettingsUpdate) error
	})
	if !ok {
		httpx.Error(w, 503, "Operation input unavailable")
		return
	}
	if err = control.EditSettingsInput(r.Context(), id, attempt, p); err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "nodes.operation.addresses", EntityType: "node_operation", EntityID: id})
	httpx.JSON(w, 200, map[string]any{"operation_id": id, "saved": true})
}
