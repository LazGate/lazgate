package web

import (
	"context"
	"errors"
	"laz/internal/common/protocol"
	"laz/internal/common/util"
	"laz/internal/server/common/storageerrors"
	"net/http"
	"strconv"
	"strings"
	"time"

	adminauthsvc "laz/internal/server/admin"
	agentshoes "laz/internal/server/agent/shoes"

	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/agent/common/cascade"

	agenthysteria "laz/internal/server/agent/hysteria"

	hysteriasettings "laz/internal/server/agent/hysteria/settings"

	workqueue "laz/internal/server/agent/operations"

	"laz/internal/server/common/access"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"

	httpx "laz/internal/server/common/web"

	store "laz/internal/server/storage"
)

func (a *App) dashboardHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if a.dashboard == nil {
		httpx.Error(w, http.StatusBadRequest, "dashboard is not configured")
		return
	}
	query := r.URL.Query()
	section := strings.TrimPrefix(r.URL.Path, a.webPrefix+"/api/v1/dashboard/")
	switch section {
	case "summary", "traffic", "traffic-servers", "servers", "downtime", "top", "online":
	default:
		w.WriteHeader(http.StatusNotFound)
		return
	}
	fromMS, _ := strconv.ParseInt(query.Get("from_ms"), 10, 64)
	toMS, _ := strconv.ParseInt(query.Get("to_ms"), 10, 64)
	limit, _ := strconv.Atoi(query.Get("limit"))
	result, err := a.dashboard.Build(adminauthsvc.Request{
		Section: section,
		FromMS:  fromMS,
		ToMS:    toMS,
		Bucket:  query.Get("bucket"),
		Limit:   limit,
	})
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	response := map[string]any{"range": result.Range}
	switch section {
	case "summary":
		response["summary"] = result.Summary
	case "traffic":
		response["traffic_over_time"] = result.TrafficOverTime
		response["transit_over_time"] = result.TransitOverTime
	case "traffic-servers":
		response["node_traffic_series"] = result.NodeTrafficSeries
	case "servers":
		items := make([]map[string]any, 0, len(result.Nodes))
		for _, node := range result.Nodes {
			items = append(items, map[string]any{"node_id": node.NodeID, "name": node.Name, "type": node.Type, "region": node.Region, "status": node.Status, "traffic_bytes": node.TrafficBytes, "availability_percent": node.AvailabilityPct, "offline_duration_ms": node.OfflineDurationMS})
		}
		response["nodes"] = items
	case "downtime":
		items := make([]map[string]any, 0, len(result.Downtime))
		for _, node := range result.Downtime {
			items = append(items, map[string]any{"node_id": node.NodeID, "name": node.Name, "window": node.Window})
		}
		response["downtime"] = items
	case "top":
		items := make([]map[string]any, 0, len(result.TopUsersByTraffic))
		for _, user := range result.TopUsersByTraffic {
			items = append(items, map[string]any{"user_id": user.UserID, "display_name": user.DisplayName, "traffic_bytes": user.TrafficBytes, "online": user.Online})
		}
		response["top_users_by_traffic"] = items
	case "online":
		items := make([]map[string]any, 0, len(result.OnlineUsers))
		for _, connection := range result.OnlineUsers {
			items = append(items, map[string]any{"connection_id": connection.ConnectionID, "display_name": connection.DisplayName, "nodes": connection.Nodes, "last_seen_ms": connection.LastSeenMS})
		}
		response["online_users"] = items
	}
	httpx.JSON(w, http.StatusOK, response)
}

func (a *App) currentStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if a.dashboard == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "status is not configured")
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	status, err := a.dashboard.Status()
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	httpx.JSON(w, http.StatusOK, status)
}

func (a *App) authMe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	principal, ok := adminauthsvc.PrincipalFromContext(r.Context())
	if !ok {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"principal": principal})
}

func (a *App) authLogin(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !httpx.SameOrigin(r, httpx.Subdomain(a.publicBaseURL, "admin")) {
		httpx.Error(w, http.StatusForbidden, "cross-site admin request rejected")
		return
	}
	var input struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	result, err := a.adminAuth.LoginWithPassword(input.Login, input.Password)
	if errors.Is(err, adminauthsvc.ErrPasswordChangeRequired) {
		httpx.JSON(w, http.StatusOK, map[string]any{
			"must_change_password":  true,
			"password_change_token": result.PasswordChangeToken,
		})
		return
	}
	if err != nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	setAdminAuthCookies(w, r, NewSessionCookie(a.adminAuth, result.SessionToken), NewRefreshCookie(a.adminAuth, result.RefreshToken, result.Session.RefreshExpiresAt))
	a.recordAudit(r.WithContext(adminauthsvc.WithPrincipal(r.Context(), result.Principal)), auditsvc.Event{
		Action:     "admin.login",
		EntityType: "admin_session",
		EntityID:   result.Session.ID,
		Details:    map[string]any{"role": result.Principal.Role},
	})
	httpx.JSON(w, http.StatusOK, adminAuthPayload(a.adminAuth, result))
}

func (a *App) authChangePassword(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !httpx.SameOrigin(r, httpx.Subdomain(a.publicBaseURL, "admin")) {
		httpx.Error(w, http.StatusForbidden, "cross-site admin request rejected")
		return
	}
	var input struct {
		PasswordChangeToken string `json:"password_change_token"`
		NewPassword         string `json:"new_password"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	result, err := a.adminAuth.ChangePassword(input.PasswordChangeToken, input.NewPassword)
	if err != nil {
		httpx.Error(w, http.StatusUnauthorized, err.Error())
		return
	}
	setAdminAuthCookies(w, r, NewSessionCookie(a.adminAuth, result.SessionToken), NewRefreshCookie(a.adminAuth, result.RefreshToken, result.Session.RefreshExpiresAt))
	a.recordAudit(r.WithContext(adminauthsvc.WithPrincipal(r.Context(), result.Principal)), auditsvc.Event{
		Action:     "admin.password_change",
		EntityType: "admin_identity",
		EntityID:   result.Session.IdentityID,
		Details:    map[string]any{"role": result.Principal.Role},
	})
	httpx.JSON(w, http.StatusOK, adminAuthPayload(a.adminAuth, result))
}

func (a *App) authRefresh(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if !httpx.SameOrigin(r, httpx.Subdomain(a.publicBaseURL, "admin")) {
		httpx.Error(w, http.StatusForbidden, "cross-site admin request rejected")
		return
	}
	cookie, err := r.Cookie(a.adminAuth.RefreshCookieName())
	if err != nil || strings.TrimSpace(cookie.Value) == "" {
		httpx.Error(w, http.StatusUnauthorized, "refresh token required")
		return
	}
	csrfToken := r.Header.Get("X-CSRF-Token")
	result, err := a.adminAuth.Refresh(cookie.Value, csrfToken)
	if err != nil {
		httpx.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	setAdminAuthCookies(w, r, NewSessionCookie(a.adminAuth, result.SessionToken), NewRefreshCookie(a.adminAuth, result.RefreshToken, result.Session.RefreshExpiresAt))
	httpx.JSON(w, http.StatusOK, adminAuthPayload(a.adminAuth, result))
}

func (a *App) authLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	principal, _ := adminauthsvc.PrincipalFromContext(r.Context())
	cookie, _ := r.Cookie(a.adminAuth.CookieName())
	if cookie != nil {
		_ = a.adminAuth.Logout(cookie.Value)
	}
	setAdminAuthCookies(w, r, ExpiredSessionCookie(a.adminAuth), ExpiredRefreshCookie(a.adminAuth))
	a.recordAudit(r.WithContext(adminauthsvc.WithPrincipal(r.Context(), principal)), auditsvc.Event{
		Action:     "admin.logout",
		EntityType: "admin_session",
		Details:    map[string]any{"role": principal.Role},
	})
	httpx.JSON(w, http.StatusOK, map[string]any{"status": "ok"})
}

func setAdminAuthCookies(w http.ResponseWriter, r *http.Request, cookies ...*http.Cookie) {
	for _, cookie := range cookies {
		cookie.Secure = requestIsHTTPS(r)
		http.SetCookie(w, cookie)
	}
}

func adminAuthPayload(auth *adminauthsvc.Authenticator, result adminauthsvc.LoginResult) map[string]any {
	payload := auth.Timings(result.Session)
	payload["principal"] = result.Principal
	payload["csrf_token"] = result.CSRFToken
	return payload
}

func requestIsHTTPS(r *http.Request) bool {
	return httpx.RequestIsHTTPS(r)
}

func (a *App) adminQR(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Value string `json:"value"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	httpx.QRCodePNG(w, input.Value)
}

func (a *App) usersHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		status := model.UserStatus(strings.TrimSpace(r.URL.Query().Get("status")))
		if r.URL.Query().Get("include") == "list" {
			limit, offset := 50, 0
			for key, target := range map[string]*int{"limit": &limit, "offset": &offset} {
				if raw := r.URL.Query().Get(key); raw != "" {
					value, e := strconv.Atoi(raw)
					if e != nil || value < 0 || (key == "limit" && (value < 1 || value > 200)) {
						httpx.Error(w, 400, "invalid pagination")
						return
					}
					*target = value
				}
			}
			items, total, err := a.store.UserListPage(status, r.URL.Query().Get("search"), limit, offset)
			if err != nil {
				httpx.StoreError(w, err)
				return
			}
			to := time.Now().UTC().UnixMilli()
			day, _ := a.calendarDay(time.Now())
			from := day.UnixMilli()
			if raw := r.URL.Query().Get("from_ms"); raw != "" {
				value, err := strconv.ParseInt(raw, 10, 64)
				if err != nil || value < 0 || value > to || to-value > (26*time.Hour).Milliseconds() {
					httpx.Error(w, http.StatusBadRequest, "invalid traffic period")
					return
				}
				from = value
			}
			ids := make([]util.UUID, 0, len(items))
			for _, v := range items {
				ids = append(ids, v.ID)
			}
			traffic, err := a.store.UserTrafficTotalsFor(from, to, ids)
			if err != nil {
				httpx.StoreError(w, err)
				return
			}
			for i := range items {
				v := traffic[items[i].ID]
				items[i].TodayBytes = v.TodayBytes
				items[i].AllTimeBytes = v.AllTimeBytes
			}
			httpx.JSON(w, http.StatusOK, map[string]any{"items": items, "total": total})
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"items": Users(FilterUsers(a.store.ListUsers(), status))})
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (a *App) userSubroutes(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, a.webPrefix+"/api/v1/users/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	id, ok := httpx.ParseUUID(w, parts[0])
	if !ok {
		return
	}
	if r.Method != http.MethodGet {
		u, e := a.store.GetUser(id)
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		if u.System {
			httpx.Error(w, 409, "Manage system users through cascade routing")
			return
		}
	}
	if len(parts) == 2 && r.Method == http.MethodGet && (parts[1] == "overview" || parts[1] == "traffic" || parts[1] == "connections") {
		a.userDetailsSection(w, r, id, parts[1])
		return
	}
	if len(parts) == 2 && r.Method == http.MethodPost {
		switch parts[1] {
		case "hold":
			a.setUserRemoteStatus(w, r, id, model.UserStatusHeld, "disabled")
			return
		case "resume":
			a.setUserRemoteStatus(w, r, id, model.UserStatusActive, "active")
			return
		case "delete":
			a.deleteRemoteUser(w, r, id)
			return
		}
	}
	if len(parts) == 2 && parts[1] == "summary" && r.Method == http.MethodGet {
		summary, err := a.store.Summary(id)
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		httpx.JSON(w, http.StatusOK, Summary(summary))
		return
	}
	if len(parts) == 2 && parts[1] == "deleted-connections" && r.Method == http.MethodGet {
		a.deletedConnectionsForUser(w, id)
		return
	}
	if len(parts) == 2 && parts[1] == "policies" {
		a.userPolicies(w, r, id)
		return
	}
	if len(parts) == 2 && parts[1] == "connection-policy" {
		a.userConnectionPolicy(w, r, id)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (a *App) enrollments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input struct {
		Username       string      `json:"username"`
		DisplayName    string      `json:"display_name"`
		ConnectionName string      `json:"connection_name"`
		NodeIDs        []util.UUID `json:"node_ids"`
		PolicyIDs      []util.UUID `json:"policy_ids"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}
	if !httpx.RequireUUIDs(w, input.NodeIDs...) || !httpx.RequireUUIDs(w, input.PolicyIDs...) {
		return
	}
	enrollment, err := a.users.Enroll(r.Context(), adminauthsvc.EnrollmentInput{
		PolicyIDs:      input.PolicyIDs,
		Username:       input.Username,
		DisplayName:    input.DisplayName,
		ConnectionName: input.ConnectionName,
		NodeIDs:        input.NodeIDs,
	})
	if err != nil {
		httpx.ServiceError(w, err)
		return
	}
	results := []map[string]any{}
	for _, item := range enrollment.Results {
		result := map[string]any{"node_id": item.Node.ID, "status": item.Status}
		if item.Err != nil {
			result["status"] = "error"
			result["error_id"] = httpx.LogError(http.StatusBadGateway, item.Err)
			results = append(results, result)
			continue
		}
		result["connection"] = ConnectionItem(item.Connection)
		results = append(results, result)
	}

	token, record, err := a.getOrCreatePortalToken(enrollment.User.ID, time.Time{})
	if err != nil {
		httpx.PrivateError(w, http.StatusInternalServerError, "internal error", err)
		return
	}
	if enrollment.SummaryErr != nil {
		httpx.StoreError(w, enrollment.SummaryErr)
		return
	}
	a.recordAudit(r, auditsvc.Event{
		Action:     "adminauthsvc.enroll",
		EntityType: "user",
		EntityID:   enrollment.User.ID,
		Details: map[string]any{
			"username":           enrollment.User.Username,
			"policy_ids":         input.PolicyIDs,
			"connection_name":    input.ConnectionName,
			"requested_node_ids": input.NodeIDs,
			"result_count":       len(results),
			"partial":            enrollment.Partial,
		},
	})
	a.publish(r.Context(), model.Event{
		Type:        "user.enrolled",
		EntityType:  "user",
		EntityID:    enrollment.User.ID,
		Actor:       "admin",
		Message:     enrollmentEventMessage(enrollment.User, enrollment.Results, enrollment.Partial),
		PayloadJSON: jsonString(map[string]any{"user": UserItem(enrollment.User), "partial": enrollment.Partial}),
	})

	status := http.StatusCreated
	if enrollment.Partial {
		status = http.StatusMultiStatus
	}
	httpx.JSON(w, status, map[string]any{
		"user":         UserItem(enrollment.User),
		"results":      results,
		"token":        token,
		"token_record": UserPortalTokens([]model.UserPortalToken{record})[0],
		"config_page":  a.absoluteURL(r, "/"+token.String()),
		"summary":      Summary(enrollment.Summary),
	})
}

func (a *App) nodes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	nodes, err := adminauthsvc.ReadNodes(r.Context(), a.store, a.operations)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	addresses, err := a.nodePublicAddresses(r.Context(), util.UUID{})
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	items := make([]map[string]any, 0, len(nodes))
	exits := a.cascadeExits(r.Context())
	for _, node := range nodes {
		item := nodeOverviewItem(node)
		addNodePublicAddress(item, addresses[node.Node.ID])
		item["cascade_exit"] = exits[node.Node.ID]
		items = append(items, item)
	}
	httpx.JSON(w, http.StatusOK, map[string]any{"items": items})
}
func nodeOverviewItem(v adminauthsvc.NodeOverview) map[string]any {
	node := v.Node
	if v.Installing {
		return map[string]any{"id": node.ID, "name": node.Name, "type": node.Type, "operation": *v.Operation, "installing": true, "created_at": node.CreatedAt}
	}
	item := map[string]any{"id": node.ID, "name": node.Name, "type": node.Type, "region": node.Region, "status": node.Status, "created_at": node.CreatedAt, "updated_at": node.UpdatedAt, "agent_status": v.Runtime.AgentStatus, "service_status": v.Runtime.ServiceStatus}
	if v.Operation != nil {
		item["operation"] = *v.Operation
	}
	if v.Instance != nil {
		instance := v.Instance
		item["instance"] = map[string]any{"id": instance.ID, "host": instance.Host, "ssh_port": instance.SSHPort, "ssh_user": instance.SSHUser, "status": instance.Status}
	}
	if !v.InstallationID.IsZero() {
		item["agent_installation_id"] = v.InstallationID
		item["last_heartbeat_at"] = jsonTime(v.Runtime.LastHeartbeatAt)
		item["online_count"] = v.OnlineCount
	}
	return item
}

func (a *App) installHysteria2Node(w http.ResponseWriter, r *http.Request) {
	a.hysteria2NodeProvision(w, r)
}

func (a *App) hysteria2NodeProvision(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var input agenthysteria.Hysteria2Request
	if !httpx.Decode(w, r, &input) {
		return
	}
	if input.AllowPackageUpgrade == nil {
		httpx.Error(w, http.StatusBadRequest, "Choose whether to allow system package upgrades")
		return
	}
	if input.DDNS != nil {
		name, err := a.ddns.InstallationName(r.Context(), input.DDNS)
		if err != nil {
			ddnsError(w, err)
			return
		}
		input.PublicDomain = name
	}
	if !input.FileSetID.IsZero() {
		if input.Settings == nil {
			httpx.Error(w, 400, "Укажите настройки Hysteria")
			return
		}
		if err := hysteriasettings.PrepareFiles(a.store, input.FileSetID, input.Settings); err != nil {
			httpx.Error(w, 400, err.Error())
			return
		}
	}
	if input.Settings != nil && input.Settings.Masquerade.Type == "file" && input.FileSetID.IsZero() {
		httpx.Error(w, 400, "Загрузите файлы или ZIP для маскировки")
		return
	}
	if r.URL.Query().Get("check") == "1" {
		a.checkHysteriaInstallation(w, r, input)
		return
	}
	if !a.acceptInstallationCheck(w, r, input) {
		return
	}
	if a.nodeInstall == nil {
		httpx.Error(w, http.StatusBadRequest, "установка сервера не настроена")
		return
	}
	operationID := store.NewID("op")
	command := agenthysteria.Hysteria2Command{
		Request:           input,
		ServerURL:         a.publicBaseURL,
		AgentGRPCTarget:   a.agentGRPCTarget,
		AgentDownloadBase: a.agentDownloadBase,
	}
	op := workqueue.Operation{ID: operationID, NodeName: input.NodeName, Kind: "hysteria2.install"}
	if !a.reserveInstall(w, r, op, input.SSHHost, input) {
		return
	}
	principal, _ := adminauthsvc.PrincipalFromContext(r.Context())
	op.Initiator = principal.IdentityID
	a.nodeInstall.StartInstall(r.Context(), a.operations, op, command, a.publish)
	httpx.JSON(w, http.StatusAccepted, map[string]any{"operation_id": operationID})
}

func (a *App) uninstallHysteria2Node(w http.ResponseWriter, r *http.Request, nodeID util.UUID) {
	a.nodeOperationMu.Lock()
	defer a.nodeOperationMu.Unlock()
	if !a.allowNodeCommand(w, r, nodeID) {
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	if a.nodeInstall == nil {
		httpx.Error(w, http.StatusBadRequest, "установка сервера не настроена")
		return
	}
	operationID := store.NewID("op")
	state, err := a.nodeInstall.PrepareHysteria2Uninstall(nodeID)
	if err != nil {
		httpx.ValidationError(w, err)
		return
	}
	principal, _ := adminauthsvc.PrincipalFromContext(r.Context())
	state.EventPrincipal = principal.IdentityID
	msg := agenthysteria.NewHysteriaUninstallMessage(operationID, state)
	kind := "vpn.cleanup"
	scheduled := "Очистка VPS запланирована. Регистрация ноды будет сохранена."
	var locks []util.UUID
	if strings.HasSuffix(r.URL.Path, "/remove-vpn") {
		st, ok := a.store.(cascade.Store)
		if !ok {
			httpx.Error(w, 503, "Cascade storage unavailable")
			return
		}
		topology, e := st.CascadeState(r.Context())
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		plan, e := topology.PlanRemoval(nodeID)
		if e != nil {
			httpx.Error(w, http.StatusConflict, e.Error())
			return
		}
		locks = topology.OperationNodes(nodeID)
		msg = agenthysteria.NewVPNRemovalMessage(operationID, state, plan)
		scheduled = "Запланировано удаление VPN и сервера из панели."
	} else if strings.HasSuffix(r.URL.Path, "/adopt-uninstall") {
		msg = agenthysteria.NewUninstallAdoptionMessage(operationID, state)
		kind = "vpn.cleanup.adopt"
		scheduled = "Запланирована проверка происхождения установки. Удаление не выполняется."
	}
	if !a.startOperation(w, r, workqueue.Operation{ID: operationID, NodeID: nodeID, NodeName: state.Node.Name, Kind: kind, LockNodeIDs: locks}, "node:"+nodeID.String(), msg) {
		return
	}
	a.recordAudit(r, auditsvc.Event{
		Action:     "nodes." + kind,
		EntityType: "node",
		EntityID:   nodeID,
		Details:    map[string]any{"operation_id": operationID, "name": state.Node.Name},
	})
	a.publish(r.Context(), model.Event{
		Type:        "hysteria.uninstall.scheduled",
		EntityType:  "node",
		EntityID:    nodeID,
		Message:     scheduled,
		PayloadJSON: jsonString(map[string]any{"operation_id": operationID, "status": "scheduled", "node_id": nodeID, "node_name": state.Node.Name}),
	})
	httpx.JSON(w, http.StatusAccepted, map[string]any{
		"operation":    map[string]any{"id": operationID, "type": kind, "status": "scheduled"},
		"operation_id": operationID,
		"node":         NodeItem(state.Node),
	})
}

func (a *App) nodeSubroutes(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, a.webPrefix+"/api/v1/nodes/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 1 && r.Method != http.MethodGet {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	id, ok := httpx.ParseUUID(w, parts[0])
	if !ok {
		return
	}
	if len(parts) == 2 && (r.Method == http.MethodPost || r.Method == http.MethodGet && parts[1] == "resume") && (parts[1] == "maintenance" || parts[1] == "resume") {
		a.nodeLifecycle(w, r, id, parts[1] == "resume")
		return
	}
	if len(parts) == 2 && r.Method == http.MethodGet {
		switch parts[1] {
		case "summary", "traffic", "active-users", "online", "downtime":
			a.nodeSection(w, r, id, parts[1])
			return
		}
	}
	if len(parts) == 2 && parts[1] == "amnezia-settings" {
		a.amneziaSettings(w, r, id)
		return
	}
	if len(parts) == 2 && parts[1] == "addresses" {
		a.nodeAddresses(w, r, id)
		return
	}
	if len(parts) == 2 && parts[1] == "hysteria-settings" {
		a.hysteriaSettings(w, r, id)
		return
	}
	if len(parts) == 2 && parts[1] == "linux-settings" {
		a.linuxSettings(w, r, id)
		return
	}
	if len(parts) == 2 && parts[1] == "shoes-settings" {
		a.shoesSettings(w, r, id)
		return
	}
	if len(parts) == 2 && parts[1] == "masque-settings" {
		a.masqueSettings(w, r, id)
		return
	}

	if len(parts) == 1 && r.Method == http.MethodGet {
		a.nodeDetails(w, r, id)
		return
	}
	if len(parts) == 2 && parts[1] == "commands" && r.Method == http.MethodPost {
		a.createNodeCommand(w, r, id)
		return
	}
	if len(parts) == 2 && (parts[1] == "remove-vpn" || parts[1] == "uninstall-hysteria2" || parts[1] == "cleanup-vps" || parts[1] == "adopt-uninstall") {
		a.uninstallHysteria2Node(w, r, id)
		return
	}
	w.WriteHeader(http.StatusNotFound)
}

func (a *App) nodeDetails(w http.ResponseWriter, r *http.Request, nodeID util.UUID) {
	a.nodeSection(w, r, nodeID, "summary")
}

func (a *App) nodeSection(w http.ResponseWriter, r *http.Request, nodeID util.UUID, section string) {
	node, err := a.store.GetNode(nodeID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	instance, err := a.store.GetActiveNodeInstanceView(nodeID)
	if err != nil && !errors.Is(err, storageerrors.ErrNotFound) {
		httpx.StoreError(w, err)
		return
	}
	installation := a.activeInstallation(instance.ID)
	runtime, _ := a.store.GetNodeRuntime(installation.ID)
	to := time.Now().UTC()
	runtime = adminauthsvc.CurrentRuntime(runtime, to)
	day, dayEnd := a.calendarDay(to)
	downtimeFrom := day.UnixMilli()
	downtimeTo := dayEnd.UnixMilli()
	query := r.URL.Query()
	if query.Has("downtime_from_ms") || query.Has("downtime_to_ms") {
		from, fromErr := strconv.ParseInt(query.Get("downtime_from_ms"), 10, 64)
		end, endErr := strconv.ParseInt(query.Get("downtime_to_ms"), 10, 64)
		maxDay := (26 * time.Hour).Milliseconds()
		if fromErr != nil || endErr != nil || from < 0 || end <= from || end > to.UnixMilli()+maxDay || end-from > maxDay {
			httpx.Error(w, http.StatusBadRequest, "invalid downtime period")
			return
		}
		downtimeFrom, downtimeTo = from, end
	}
	var intervals []model.NodeStatusInterval
	if section == "downtime" && !instance.ID.IsZero() && downtimeFrom < to.UnixMilli() {
		intervals, err = a.store.ListInstanceStatusIntervals(instance.ID, downtimeFrom, min(downtimeTo, to.UnixMilli()))
		if err != nil {
			httpx.PrivateError(w, http.StatusInternalServerError, "internal error", err)
			return
		}
	}
	var online []model.NodeOnlineConnection
	if (section == "summary" || section == "online") && runtime.AgentStatus == "online" {
		online = a.store.ListNodeOnlineConnections(instance.ID)
	}
	activeConnections := map[string]struct{}{}
	for _, item := range online {
		if item.Count > 0 {
			key := "connection:" + item.ConnectionID.String()
			if item.ConnectionID.IsZero() {
				key = "native:" + item.NativeAuthID
			}
			activeConnections[key] = struct{}{}
		}
	}
	trafficFrom := day.UnixMilli()
	if query.Has("traffic_from_ms") {
		from, parseErr := strconv.ParseInt(query.Get("traffic_from_ms"), 10, 64)
		if parseErr != nil || from < 0 || from > to.UnixMilli() || to.UnixMilli()-from > (26*time.Hour).Milliseconds() {
			httpx.Error(w, http.StatusBadRequest, "invalid traffic period")
			return
		}
		trafficFrom = from
	}
	if section == "online" {
		names, err := a.store.NodeConnectionNames(nodeID)
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"online": nodeOnlineViews(online, names)})
		return
	}
	if section == "downtime" {
		httpx.JSON(w, http.StatusOK, map[string]any{"downtime": adminauthsvc.NodeDowntimeWindow(downtimeFrom, downtimeTo, intervals, runtime, installation.ID, to)})
		return
	}
	usageSection := section
	if section == "active-users" {
		usageSection = "usage"
	}
	usage, err := a.store.NodeUsageSummary(instance.ID, trafficFrom, to.UnixMilli(), usageSection)
	if err != nil {
		httpx.PrivateError(w, http.StatusInternalServerError, "internal error", err)
		return
	}
	userUsageViews := make([]map[string]any, 0, len(usage.Users))
	for _, user := range usage.Users {
		connections := make([]map[string]string, 0, len(user.Connections))
		for _, connection := range user.Connections {
			connections = append(connections, map[string]string{"id": connection.ConnectionID.String(), "name": connection.ConnectionName})
		}
		userUsageViews = append(userUsageViews, map[string]any{"user_id": user.UserID, "user_name": user.UserName, "connections": connections, "tx_bytes": user.TXBytes, "rx_bytes": user.RXBytes, "total_bytes": user.TXBytes + user.RXBytes})
	}
	switch section {
	case "traffic":
		httpx.JSON(w, http.StatusOK, map[string]any{"traffic_over_time": adminauthsvc.HourlyTrafficInLocation(usage.Hourly, trafficFrom, to.UnixMilli(), a.timezoneLocation())})
		return
	case "active-users":
		httpx.JSON(w, http.StatusOK, map[string]any{"usage_users": userUsageViews})
		return
	}
	addresses, err := a.nodePublicAddresses(r.Context(), node.ID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	nodeItem := map[string]any{"id": node.ID, "name": node.Name, "type": node.Type, "region": node.Region, "status": node.Status, "updated_at": node.UpdatedAt}
	addNodePublicAddress(nodeItem, addresses[node.ID])
	response := map[string]any{
		"node":    nodeItem,
		"runtime": map[string]any{"agent_status": runtime.AgentStatus, "service_status": runtime.ServiceStatus, "last_heartbeat_at": jsonTime(runtime.LastHeartbeatAt), "agent_version": runtime.AgentVersion, "protocol_version": runtime.ProtocolVersion},
		"totals":  map[string]any{"tx_bytes": usage.TXBytes, "rx_bytes": usage.RXBytes, "total_bytes": usage.TXBytes + usage.RXBytes, "active_connection_count": len(activeConnections)},
	}
	if node.Type == model.NodeTypeNativeShoes {
		info := response["runtime"].(map[string]any)
		info["certificate_status"] = runtime.CertificateStatus(time.Now())
		info["certificate_expires_at"] = runtime.CertificateExpiresAt
	}
	if a.operations != nil {
		op, err := a.operations.ActiveOperation(r.Context(), nodeID)
		if err == nil {
			response["operation"] = map[string]any{"id": op.ID, "kind": op.Kind, "state": op.State}
		} else if !errors.Is(err, storageerrors.ErrNotFound) {
			httpx.StoreError(w, err)
			return
		}
	}
	httpx.JSON(w, http.StatusOK, response)
}

func (a *App) createNodeCommand(w http.ResponseWriter, r *http.Request, nodeID util.UUID) {
	if !a.allowNodeChange(w, r, nodeID) {
		return
	}
	node, err := a.store.GetNode(nodeID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if node.Status == model.StatusDeleted {
		httpx.StoreError(w, storageerrors.ErrNotFound)
		return
	}
	var input struct {
		Type string `json:"type"`
	}
	if !httpx.Decode(w, r, &input) {
		return
	}

	command := input.Type
	switch command {
	case protocol.CollectLogs, protocol.DumpStreams:
		if !a.allowNodeCommand(w, r, nodeID) {
			return
		}
		if node.Type == model.NodeTypeNativeHy2 || (node.Type == model.NodeTypeNativeAmneziaWG || node.Type == model.NodeTypeNativeMasque || node.Type == model.NodeTypeNativeShoes) && command == protocol.CollectLogs {
			a.serveDiagnostic(w, r, node, command)
			return
		}
	case agentshoes.UpdateFork:
		if _, ok := adminauthsvc.Authorize(r.Context(), adminauthsvc.PermissionSettingsWrite); !ok {
			httpx.Error(w, 403, "Forbidden")
			return
		}
		if node.Type != model.NodeTypeNativeShoes || node.Status != model.StatusActive || a.shoesInstall == nil || agentshoes.ValidateSource(a.shoesInstall.ReleaseBase) != nil {
			httpx.Error(w, 409, "Invalid Shoes release source")
			return
		}
		a.scheduleRestart(w, r, node, agentshoes.UpdateFork, command)
		return
	case protocol.RestartVPN:
		kind := "hysteria2.restart"
		if node.Type == model.NodeTypeNativeShoes {
			kind = "shoes.restart"
		}
		if node.Type == model.NodeTypeNativeAmneziaWG {
			kind = "amneziawg.restart"
		}
		if node.Type == model.NodeTypeNativeMasque {
			kind = "masque.restart"
		}
		if node.Type == model.NodeTypeNativeHy2 || node.Type == model.NodeTypeNativeAmneziaWG || node.Type == model.NodeTypeNativeMasque || node.Type == model.NodeTypeNativeShoes {
			a.scheduleRestart(w, r, node, kind, command)
			return
		}
	}

	httpx.Error(w, http.StatusBadRequest, "Команда не поддерживается этим сервером")
}

func (a *App) scheduleRestart(w http.ResponseWriter, r *http.Request, node model.Node, kind string, command string) {
	a.nodeOperationMu.Lock()
	defer a.nodeOperationMu.Unlock()
	if !a.allowNodeChange(w, r, node.ID) {
		return
	}
	instance, err := a.store.GetActiveNodeInstance(node.ID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if a.activeInstallation(instance.ID).ID.IsZero() {
		httpx.Error(w, http.StatusConflict, "active agent installation not found")
		return
	}
	principal, _ := adminauthsvc.PrincipalFromContext(r.Context())
	id := store.NewID("op")
	payload := workqueue.RestartPayload{ID: id, NodeID: node.ID, Initiator: principal.IdentityID, Command: command, NodeType: node.Type, Deadline: time.Now().Add(time.Hour)}
	op := workqueue.Operation{ID: id, NodeID: node.ID, NodeName: node.Name, Kind: kind}
	if !a.startOperation(w, r, op, "node:"+node.ID.String(), payload.Message()) {
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "nodes.command", EntityType: "node", EntityID: node.ID, Details: map[string]any{"operation_id": id, "type": command}})
	httpx.JSON(w, http.StatusAccepted, map[string]any{"operation_id": id})
}

func (a *App) serveDiagnostic(w http.ResponseWriter, r *http.Request, node model.Node, kind string) {
	w.Header().Set("Cache-Control", "no-store")
	if a.runDiagnostic == nil {
		httpx.Error(w, http.StatusServiceUnavailable, "Агент не на связи")
		return
	}
	result, err := a.runDiagnostic(r.Context(), node, kind)
	switch {
	case r.Context().Err() != nil:
		return
	case errors.Is(err, agentprotocol.ErrAgentNodeNotConnected), errors.Is(err, agentprotocol.ErrAgentSessionReplaced):
		httpx.Error(w, http.StatusServiceUnavailable, "Агент не на связи")
	case errors.Is(err, context.DeadlineExceeded):
		httpx.Error(w, http.StatusGatewayTimeout, "Агент не ответил вовремя")
	case err != nil:
		httpx.Error(w, http.StatusBadGateway, "Агент не смог получить данные")
	default:
		httpx.JSON(w, http.StatusOK, map[string]string{"result": result})
	}
}

func jsonTime(value time.Time) any {
	if value.IsZero() {
		return nil
	}
	return value
}

func nodeOnlineViews(items []model.NodeOnlineConnection, names map[util.UUID]string) []map[string]any {
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		name := names[item.ConnectionID]
		if name == "" {
			name = item.ConnectionID.String()
		}
		if name == "" {
			name = item.NativeAuthID
		}
		out = append(out, map[string]any{
			"display_name":     name,
			"native_auth_id":   item.NativeAuthID,
			"node_instance_id": item.NodeInstanceID,
			"connection_id":    item.ConnectionID,
			"count":            item.Count,
			"first_seen_at":    item.FirstSeenAt,
			"last_seen_at":     item.LastSeenAt,
		})
	}
	return out
}

func (a *App) activeInstallation(instanceID util.UUID) model.AgentInstallation {
	installation, _ := a.store.GetActiveAgentInstallation(instanceID)
	return installation
}

func (a *App) tokens(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var input struct {
			Scope     string    `json:"scope"`
			UserID    util.UUID `json:"user_id"`
			ExpiresAt time.Time `json:"expires_at"`
		}
		if !httpx.Decode(w, r, &input) {
			return
		}
		switch input.Scope {
		case "portal":
			if input.UserID.IsZero() {
				httpx.Error(w, http.StatusBadRequest, "user_id is required")
				return
			}
			raw, record, err := a.getOrCreatePortalToken(input.UserID, input.ExpiresAt)
			if err != nil {
				httpx.StoreError(w, err)
				return
			}
			a.recordAudit(r, auditsvc.Event{Action: "tokens.portal.create", EntityType: "user_portal_token", EntityID: record.ID, Details: map[string]any{"user_id": record.UserID}})
			httpx.JSON(w, http.StatusCreated, map[string]any{"token": raw, "record": UserPortalTokens([]model.UserPortalToken{record})[0], "config_page": a.absoluteURL(r, "/"+raw.String())})
		default:
			httpx.Error(w, http.StatusBadRequest, "scope must be portal")
		}
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func (a *App) accessSubroutes(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, a.webPrefix+"/api/v1/connections/")
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) == 1 && parts[0] == "provision" && r.Method == http.MethodPost {
		a.provisionAccess(w, r)
		return
	}
	id, ok := httpx.ParseUUID(w, parts[0])
	if !ok {
		return
	}
	if len(parts) != 2 || r.Method != http.MethodPost {
		w.WriteHeader(http.StatusNotFound)
		return
	}

	connectionID, action := id, parts[1]
	if c, e := a.store.GetConnection(id); e == nil && !a.allowNodeChange(w, r, c.NodeID) {
		return
	}
	if c, e := a.store.GetConnection(id); e == nil {
		if u, e := a.store.GetUser(c.UserID); e == nil && u.System {
			httpx.Error(w, 409, "Manage system users through cascade routing")
			return
		}
	}
	switch action {
	case "hold":
		a.setAccessRemoteStatus(w, r, connectionID, model.ConnectionStatusHeld, "disabled")
	case "resume":
		a.setAccessRemoteStatus(w, r, connectionID, model.ConnectionStatusActive, "active")
	case "delete":
		a.deleteRemoteAccess(w, r, connectionID)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (a *App) deletedConnectionsForUser(w http.ResponseWriter, userID util.UUID) {
	user, err := a.store.GetUser(userID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	rows := []map[string]any{}
	items, err := a.store.UserConnections(userID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	for _, item := range items {
		connection := item.Connection
		if connection.DesiredStatus != model.ConnectionStatusDeleted {
			continue
		}
		node := item.Node
		rows = append(rows, map[string]any{
			"connection": ConnectionItem(connection),
			"user":       UserItem(user),
			"node":       NodeItem(node),
		})
	}
	httpx.JSON(w, http.StatusOK, map[string]any{
		"user":  UserItem(user),
		"items": rows,
	})
}

func userLabel(user model.User, fallback util.UUID) string {
	if label := strings.TrimSpace(user.DisplayName); label != "" {
		return label
	}
	if label := strings.TrimSpace(user.Username); label != "" {
		return label
	}
	return fallback.String()
}

func nodeLabel(node model.Node, fallback util.UUID) string {
	if label := strings.TrimSpace(node.Name); label != "" {
		return label
	}
	return fallback.String()
}

func (a *App) userEventLabel(userID util.UUID) string {
	user, err := a.store.GetUser(userID)
	if err != nil {
		return userID.String()
	}
	return userLabel(user, userID)
}

func (a *App) nodeEventLabel(nodeID util.UUID) string {
	node, err := a.store.GetNode(nodeID)
	if err != nil {
		return nodeID.String()
	}
	return nodeLabel(node, nodeID)
}

func enrollmentEventMessage(user model.User, results []adminauthsvc.EnrollmentNodeResult, partial bool) string {
	userName := userLabel(user, user.ID)
	nodeNames := make([]string, 0, len(results))
	for _, item := range results {
		if item.Err != nil {
			continue
		}
		nodeNames = append(nodeNames, nodeLabel(item.Node, item.Node.ID))
	}
	if len(nodeNames) == 0 {
		if partial {
			return "Пользователь " + userName + " создан, но подключения созданы частично."
		}
		return "Пользователь " + userName + " создан."
	}
	prefix := "Подключения для " + userName + " запланированы на "
	if len(nodeNames) == 1 {
		prefix = "Подключение для " + userName + " запланировано на "
	}
	message := prefix + strings.Join(nodeNames, ", ") + "."
	if partial {
		message = "Частично: " + message
	}
	return message
}

func (a *App) provisionAccess(w http.ResponseWriter, r *http.Request) {
	var input struct {
		GroupID  util.UUID      `json:"group_id"`
		UserID   util.UUID      `json:"user_id"`
		NodeID   util.UUID      `json:"node_id"`
		Name     string         `json:"name"`
		Protocol model.Protocol `json:"protocol"`
	}
	if !httpx.DecodeStrict(w, r, &input) {
		return
	}
	if input.UserID.IsZero() || input.NodeID.IsZero() || (input.GroupID.IsZero() && strings.TrimSpace(input.Name) == "") || input.Protocol == "" {
		httpx.Error(w, http.StatusBadRequest, "user_id, node_id, protocol and either name or group_id are required")
		return
	}

	node, err := a.store.GetNode(input.NodeID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if input.Protocol != connections.EnrollmentProtocolForNode(node) {
		httpx.Error(w, http.StatusBadRequest, "unsupported operation")
		return
	}
	user, err := a.store.GetUser(input.UserID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	policies := access.New(a.store)
	policy := policies.EffectivePolicy(user.ID)
	if user.System || user.Status != model.UserStatusActive || policy.ConnectionLimit == 0 {
		httpx.ServiceError(w, access.ErrForbidden)
		return
	}
	if _, err := policies.AllowedNodes(policy, []util.UUID{node.ID}); err != nil {
		httpx.ServiceError(w, err)
		return
	}
	if !a.allowNodeChange(w, r, node.ID) {
		return
	}
	existing, err := a.provisionedConnection(user.ID, node.ID, input.GroupID, strings.TrimSpace(input.Name))
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if !existing.ID.IsZero() {
		if err := a.connections.EnsureEnrollmentRefresh(r.Context(), existing); err != nil {
			httpx.PrivateError(w, http.StatusBadGateway, "remote operation failed", err)
			return
		}
		httpx.JSON(w, http.StatusOK, map[string]any{"connection": ConnectionItem(existing)})
		return
	}
	if err := policies.CheckConnectionLimit(user.ID, policy.ConnectionLimit, 1); err != nil {
		httpx.ServiceError(w, err)
		return
	}
	result, err := a.connections.CreateConnection(r.Context(), connections.ConnectionInput{
		GroupID:  input.GroupID,
		UserID:   input.UserID,
		Node:     node,
		Protocol: input.Protocol,
		Name:     input.Name,
	})
	if err != nil {
		if strings.HasPrefix(err.Error(), "unsupported") {
			httpx.Error(w, http.StatusBadRequest, "unsupported operation")
			return
		}
		if errors.Is(err, storageerrors.ErrNotFound) || errors.Is(err, storageerrors.ErrDuplicateConnection) {
			httpx.StoreError(w, err)
			return
		}
		httpx.PrivateError(w, http.StatusBadGateway, "remote operation failed", err)
		return
	}
	a.recordAudit(r, auditsvc.Event{
		Action:     "connections.provision",
		EntityType: "connection",
		EntityID:   result.Connection.ID,
		Details:    map[string]any{"user_id": result.Connection.UserID, "node_id": result.Connection.NodeID, "name": result.Connection.Name, "protocol": result.Connection.Protocol},
	})
	userName := a.userEventLabel(result.Connection.UserID)
	nodeName := a.nodeEventLabel(result.Connection.NodeID)
	a.publish(r.Context(), model.Event{
		Type:        "connection.created",
		EntityType:  "connection",
		EntityID:    result.Connection.ID,
		Actor:       "admin",
		Message:     "Подключение " + result.Connection.Name + " для " + userName + " запланировано на " + nodeName + ".",
		PayloadJSON: jsonString(map[string]any{"user_id": result.Connection.UserID, "user_name": userName, "connection_id": result.Connection.ID, "connection_name": result.Connection.Name, "node_id": result.Connection.NodeID, "node_name": nodeName}),
	})
	httpx.JSON(w, http.StatusCreated, map[string]any{
		"connection": ConnectionItem(result.Connection),
	})
}

// provisionedConnection searches only the requested group belonging to the
// target user. A saved member can be retried without consuming another slot.
func (a *App) provisionedConnection(userID, nodeID, groupID util.UUID, name string) (model.Connection, error) {
	groups, err := a.store.ConnectionGroups(userID)
	if err != nil {
		return model.Connection{}, err
	}
	for _, group := range groups {
		if (!groupID.IsZero() && group.ID != groupID) || (groupID.IsZero() && group.Name != name) {
			continue
		}
		for _, id := range group.ConnectionIDs {
			connection, err := a.store.GetConnection(id)
			if err != nil {
				return model.Connection{}, err
			}
			if connection.UserID == userID && connection.NodeID == nodeID && connection.DesiredStatus == model.ConnectionStatusActive {
				return connection, nil
			}
		}
		return model.Connection{}, nil
	}
	if !groupID.IsZero() {
		return model.Connection{}, storageerrors.ErrNotFound
	}
	return model.Connection{}, nil
}
