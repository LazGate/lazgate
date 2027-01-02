package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"laz/internal/common/protocol/shoes/config"
	"laz/internal/common/util"
	"laz/internal/server/admin"
	"laz/internal/server/agent/common"
	"laz/internal/server/agent/linuxsettings"
	"laz/internal/server/agent/provisioning"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

func (a *App) linuxSettings(w http.ResponseWriter, r *http.Request, id util.UUID) {
	w.Header().Set("Cache-Control", "no-store")
	if _, ok := admin.Authorize(r.Context(), admin.PermissionNodesWrite); !ok {
		httpx.Error(w, 403, "Forbidden")
		return
	}
	node, err := a.store.GetNode(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	st, ok := a.store.(interface {
		provisioning.NodeSSHStore
		GetActiveAgentInstallation(util.UUID) (model.AgentInstallation, error)
	})
	if !ok || node.Type != model.NodeTypeNativeShoes || node.Status != model.StatusActive || a.shoesInstall == nil || a.shoesInstall.Hub == nil {
		httpx.Error(w, 409, "Настройки недоступны для этого сервера")
		return
	}
	inst, err := st.GetActiveNodeInstance(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	agent, err := st.GetActiveAgentInstallation(inst.ID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	run := func(ctx context.Context, body string) (string, error) {
		return provisioning.RunNodeScript(ctx, st, id, body)
	}
	if r.Method == http.MethodGet {
		c, err := a.store.GetHysteria2NodeConfig(id)
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		s, err := config.Decode([]byte(c.SettingsJSON))
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		size := 8 << 20
		if v := s.Global["quic_socket_buffer"]; v > 0 {
			size = v
		}
		if v := s.Windows["quic_socket_buffer"]; v > 0 {
			size = v
		}
		ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
		defer cancel()
		info, err := linuxsettings.Inspect(ctx, run, r.URL.Query().Get("interface"), size)
		if err != nil {
			httpx.Error(w, 502, "Cannot inspect Linux network settings")
			return
		}
		httpx.JSON(w, 200, info)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(405)
		return
	}
	var p linuxsettings.Plan
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536))
	dec.DisallowUnknownFields()
	if dec.Decode(&p) != nil || dec.Decode(new(any)) != io.EOF || !p.Confirmed {
		httpx.Error(w, 400, "Invalid network plan")
		return
	}
	if !a.allowNodeChange(w, r, id) {
		return
	}
	res, err := linuxsettings.Apply(r.Context(), run, func(ctx context.Context) error {
		return common.VerifyManagementExchange(ctx, a.shoesInstall.Hub, id, agent.ID)
	}, agent.ID, p)
	a.recordAudit(r, auditsvc.Event{Action: "nodes.network.linux", EntityType: "node", EntityID: id, Details: map[string]any{"confirmed": err == nil, "disable": p.Disable, "warnings": res.Warnings}})
	if errors.Is(err, linuxsettings.ErrUnconfirmed) {
		httpx.Error(w, 502, "Network recovery unconfirmed. Verify the host before retrying.")
		return
	}
	if err != nil {
		httpx.Error(w, 409, "Network plan rejected or rolled back")
		return
	}
	httpx.JSON(w, 200, res)
}
