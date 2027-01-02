package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"laz/internal/common/util"
	amneziasettings "laz/internal/server/agent/amnezia/settings"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

func (a *App) amneziaSettings(w http.ResponseWriter, r *http.Request, nodeID util.UUID) {
	node, err := a.store.GetNode(nodeID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if node.Type != model.NodeTypeNativeAmneziaWG || node.Status == model.StatusDeleted {
		httpx.Error(w, http.StatusConflict, "Настройки недоступны для этого сервера")
		return
	}
	c, err := a.store.GetAmneziaWGNodeConfig(nodeID)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if r.Method == http.MethodGet {
		a.settingsView(w, r, AmneziaSettingsItem(c), nodeID, c.EndpointHost, c.OutgoingIPv6)
		return
	}
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST, PUT")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var request struct {
		amneziasettings.Input
		Network *provisioning.NetworkSettings `json:"network"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 800000))
	d.DisallowUnknownFields()
	if d.Decode(&request) != nil || d.Decode(new(any)) != io.EOF {
		httpx.Error(w, 400, "Некорректные параметры настроек")
		return
	}
	input := request.Input
	input.EndpointHost, err = a.networkEndpoint(r, nodeID, request.Network, input.EndpointHost)
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	if input.Version != c.ConfigVersionMS {
		httpx.Error(w, 409, "Настройки уже изменены. Откройте форму заново")
		return
	}
	previous := c
	if request.Network != nil {
		if request.Network.OutgoingIPv6 == provisioning.IPv6On {
			if input.MTU < 1280 {
				httpx.Error(w, 400, "Для IPv6 MTU должен быть не меньше 1280")
				return
			}
			c.OutgoingIPv6 = true
		}
		if request.Network.OutgoingIPv6 == provisioning.IPv6Off {
			c.OutgoingIPv6 = false
			input.IPv6Mode = "off"
			input.IPv6Networks = ""
		}
	}
	c, err = input.Apply(c)
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	c, err = amneziasettings.Candidate(a.store, c, input.Version)
	var validation amneziasettings.ValidationError
	if errors.As(err, &validation) {
		httpx.Error(w, 400, validation.Error())
		return
	}
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	a.scheduleSettings(w, r, node, workqueue.SettingsUpdate{Amnezia: &c, PreviousAmnezia: &previous, Network: request.Network})
}
