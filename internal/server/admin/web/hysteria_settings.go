package web

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"

	hy2config "laz/internal/common/protocol/hysteria/config"
	"laz/internal/common/util"
	hysteriasettings "laz/internal/server/agent/hysteria/settings"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

func (a *App) hysteriaSettings(w http.ResponseWriter, r *http.Request, id util.UUID) {
	node, err := a.store.GetNode(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if node.Type != model.NodeTypeNativeHy2 || node.Status == model.StatusDeleted {
		httpx.Error(w, 409, "Настройки недоступны для этого сервера")
		return
	}
	c, err := a.store.GetHysteria2NodeConfig(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if c.SettingsJSON == "" {
		httpx.Error(w, 409, "Снимок настроек отсутствует. Нельзя безопасно редактировать сервер без его фактической конфигурации")
		return
	}
	if r.Method == http.MethodGet {
		v, e := hysteriasettings.Public(a.store, c)
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		v.ManagedCascade, e = hysteriasettings.ManagedCascade(r.Context(), a.store, id)
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		a.settingsView(w, r, v, id, c.EndpointHost, hysteriasettings.OutgoingIPv6Enabled(c))
		return
	}
	if r.Method != http.MethodPut && r.Method != http.MethodPost {
		w.Header().Set("Allow", "GET, POST, PUT")
		w.WriteHeader(405)
		return
	}
	var request struct {
		hysteriasettings.Input
		Network *provisioning.NetworkSettings `json:"network"`
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512000))
	d.DisallowUnknownFields()
	if d.Decode(&request) != nil || d.Decode(new(any)) != io.EOF {
		httpx.Error(w, 400, "Некорректные параметры настроек")
		return
	}
	in := request.Input
	in.EndpointHost, err = a.networkEndpoint(r, id, request.Network, in.EndpointHost)
	if err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	if in.Version != c.ConfigVersionMS {
		httpx.Error(w, 409, "Настройки уже изменены. Откройте форму заново")
		return
	}
	if err := hysteriasettings.PrepareFiles(a.store, in.FileSetID, &in.Settings); err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	// Validate user input before persistence, so storage failures never leak internals.
	candidate := in.Settings
	if candidate.Obfs.Password == "" {
		candidate.Obfs.Password = c.ObfsPassword
	}
	if err := validateHysteriaInput(in, candidate); err != nil {
		httpx.Error(w, 400, err.Error())
		return
	}
	previous := c
	c, err = hysteriasettings.Candidate(a.store, c, in)
	var validation hysteriasettings.ValidationError
	if errors.As(err, &validation) {
		httpx.Error(w, 400, validation.Error())
		return
	}
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	a.scheduleSettings(w, r, node, workqueue.SettingsUpdate{Hysteria: &c, PreviousHysteria: &previous, Network: request.Network})
}

func validateHysteriaInput(in hysteriasettings.Input, c hy2config.Config) error {
	if !hy2config.Domain(in.EndpointHost) || in.EndpointPort < 1 || in.EndpointPort > 65535 {
		return errors.New("Укажите корректный публичный домен и порт 1–65535")
	}
	return hy2config.Validate(c)
}
