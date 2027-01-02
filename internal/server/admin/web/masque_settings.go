package web

import (
	"encoding/json"
	"io"
	cfg "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
	"net/http"
	"time"
)

type masqueSettingsInput struct {
	Endpoint string                        `json:"endpoint_host"`
	Version  int64                         `json:"config_version_ms"`
	Settings cfg.Config                    `json:"settings"`
	Network  *provisioning.NetworkSettings `json:"network,omitempty"`
}

func masqueSettingsView(c model.MasqueNodeConfig) (map[string]any, error) {
	settings, err := cfg.Decode([]byte(c.SettingsJSON))
	return map[string]any{"endpoint_host": c.EndpointHost, "config_version_ms": c.ConfigVersionMS, "settings": settings}, err
}
func (a *App) masqueSettings(w http.ResponseWriter, r *http.Request, id util.UUID) {
	node, err := a.store.GetNode(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if node.Type != model.NodeTypeNativeMasque || node.Status == model.StatusDeleted {
		httpx.Error(w, 409, "Настройки недоступны для этого сервера")
		return
	}
	c, err := a.store.GetMasqueNodeConfig(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if r.Method == http.MethodGet {
		view, e := masqueSettingsView(c)
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		a.settingsView(w, r, view, id, c.EndpointHost, c.OutgoingIPv6)
		return
	}
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST, PUT")
		w.WriteHeader(405)
		return
	}
	var in masqueSettingsInput
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512000))
	d.DisallowUnknownFields()
	if d.Decode(&in) != nil || d.Decode(new(any)) != io.EOF {
		httpx.Error(w, 400, "Некорректные параметры настроек")
		return
	}
	in.Endpoint, err = a.networkEndpoint(r, id, in.Network, in.Endpoint)
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	if in.Version != c.ConfigVersionMS {
		httpx.Error(w, 409, "Настройки уже изменены. Откройте форму заново")
		return
	}
	if err = cfg.ValidateEndpoint(in.Endpoint); err == nil {
		err = cfg.Validate(in.Settings)
	}
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	previous := c
	raw, err := json.Marshal(in.Settings)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	c.EndpointHost, c.SettingsJSON, c.ConfigVersionMS = in.Endpoint, string(raw), max(time.Now().UnixMilli(), c.ConfigVersionMS+1)
	a.scheduleSettings(w, r, node, operations.SettingsUpdate{Masque: &c, PreviousMasque: &previous, Network: in.Network})
}
