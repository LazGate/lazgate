package web

import (
	"bytes"
	"encoding/json"
	"io"
	"laz/internal/server/admin"
	"net/http"
	"time"

	"laz/internal/common/protocol/shoes/config"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	httpx "laz/internal/server/common/web"
)

func shoesSettingsView(c model.Hysteria2NodeConfig) (map[string]any, error) {
	s, err := config.Decode([]byte(c.SettingsJSON))
	if err != nil {
		return nil, err
	}
	acl, groups := s.ACLYAML != "", s.OutboundYAML != ""
	s.ACLYAML, s.OutboundYAML = "", ""
	s.Salamander = ""
	s.LocalHTTP = ""
	return map[string]any{"acl_set": acl, "outbound_set": groups, "endpoint_host": c.EndpointHost, "endpoint_port": c.EndpointPort, "settings": s, "config_version_ms": c.ConfigVersionMS, "applied_config_version_ms": c.AppliedConfigVersionMS, "obfs_enabled": c.ObfsEnabled, "obfs_password_set": c.ObfsPassword != ""}, nil
}

func (a *App) shoesSettings(w http.ResponseWriter, r *http.Request, id util.UUID) {
	node, err := a.store.GetNode(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if node.Type != model.NodeTypeNativeShoes || node.Status == model.StatusDeleted {
		httpx.Error(w, 409, "Настройки недоступны для этого сервера")
		return
	}
	c, err := a.store.GetHysteria2NodeConfig(id)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	if r.Method == http.MethodPost && r.URL.Query().Get("read_fragments") == "1" {
		if _, ok := admin.Authorize(r.Context(), admin.PermissionNodesWrite); !ok {
			httpx.Error(w, 403, "Forbidden")
			return
		}
		s, e := config.Decode([]byte(c.SettingsJSON))
		if e != nil {
			httpx.StoreError(w, e)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		httpx.JSON(w, 200, map[string]string{"acl_yaml": s.ACLYAML, "outbound_yaml": s.OutboundYAML})
		return
	}
	if r.Method == http.MethodGet {
		view, err := shoesSettingsView(c)
		if err != nil {
			httpx.StoreError(w, err)
			return
		}
		a.settingsView(w, r, view, id, c.EndpointHost, c.UseIPv6)
		return
	}
	if r.Method != http.MethodPost && r.Method != http.MethodPut {
		w.Header().Set("Allow", "GET, POST, PUT")
		w.WriteHeader(405)
		return
	}
	var input struct {
		Version  int64                         `json:"config_version_ms"`
		Domain   string                        `json:"endpoint_host"`
		Port     uint16                        `json:"endpoint_port"`
		Obfs     bool                          `json:"obfs_enabled"`
		Settings json.RawMessage               `json:"settings"`
		Network  *provisioning.NetworkSettings `json:"network"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512000))
	dec.DisallowUnknownFields()
	if dec.Decode(&input) != nil || dec.Decode(new(any)) != io.EOF {
		httpx.Error(w, 400, "Некорректные параметры настроек")
		return
	}
	if input.Version != c.ConfigVersionMS {
		httpx.Error(w, 409, "Настройки уже изменены. Откройте форму заново")
		return
	}
	domain, err := a.networkEndpoint(r, id, input.Network, input.Domain)
	if err != nil || !util.PublicDomain(domain) || input.Port == 0 {
		httpx.Error(w, 400, "Укажите корректный публичный домен и порт 1–65535")
		return
	}
	old, err := config.Decode([]byte(c.SettingsJSON))
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	s, err := config.Decode(input.Settings)
	if err != nil || s.LocalHTTP != "" || s.Staging != old.Staging {
		httpx.Error(w, 400, "Некорректные параметры настроек")
		return
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(input.Settings, &fields) != nil {
		httpx.Error(w, 400, "Некорректные параметры настроек")
		return
	}
	for name, prev := range map[string]string{"acl_yaml": old.ACLYAML, "outbound_yaml": old.OutboundYAML} {
		if value, ok := fields[name]; ok {
			if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
				httpx.Error(w, 400, "Некорректные параметры настроек")
				return
			}
		} else if name == "acl_yaml" {
			s.ACLYAML = prev
		} else {
			s.OutboundYAML = prev
		}
	}
	s.LocalHTTP = old.LocalHTTP
	s.BindIPv4Only = old.BindIPv4Only
	s.Port = input.Port
	if !input.Obfs {
		s.Salamander = ""
	} else if s.Salamander == "" {
		s.Salamander = c.ObfsPassword
	}
	if s.Validate() != nil || input.Obfs && s.Salamander == "" {
		httpx.Error(w, 400, "Некорректные параметры настроек")
		return
	}
	raw, err := json.Marshal(s)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	next := c
	next.EndpointHost = domain
	next.EndpointPort = int(s.Port)
	next.ObfsEnabled = input.Obfs
	next.ObfsType = ""
	if input.Obfs {
		next.ObfsType = "salamander"
	}
	next.ObfsPassword = s.Salamander
	next.SettingsJSON = string(raw)
	next.UpdatedAt = time.Now().UTC()
	next.ConfigVersionMS = max(c.ConfigVersionMS+1, next.UpdatedAt.UnixMilli())
	a.scheduleSettings(w, r, node, operations.SettingsUpdate{Shoes: &next, PreviousShoes: &c, Network: input.Network})
}
