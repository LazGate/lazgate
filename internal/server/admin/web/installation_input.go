package web

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/go-chi/chi/v5"
	hyconfig "laz/internal/common/protocol/hysteria/config"
	masqueconfig "laz/internal/common/protocol/masque/config"
	shoesconfig "laz/internal/common/protocol/shoes/config"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	adminauth "laz/internal/server/admin"
	"laz/internal/server/agent/amnezia"
	awgsettings "laz/internal/server/agent/amnezia/settings"
	"laz/internal/server/agent/hysteria"
	"laz/internal/server/agent/masque"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/preflight"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/agent/shoes"
	auditsvc "laz/internal/server/common/audit"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	httpx "laz/internal/server/common/web"
	"net/http"
	"strings"
)

type installationInputStore interface {
	InstallationInput(context.Context, util.UUID) (operations.Operation, queue.Message, error)
	EditInstallationInput(context.Context, util.UUID, util.UUID, func(string, queue.Message) (queue.Message, error)) error
}

var editableInstallationFields = map[string]bool{"node_name": true, "region": true, "ssh_host": true, "ssh_port": true, "bootstrap_user": true, "bootstrap_password": true, "settings": true, "public_domain": true, "hysteria_port": true, "file_set_id": true, "outgoing_ipv6": true, "ddns": true, "allow_package_upgrade": true, "enable_ufw": true}

func secretInputKey(key string) bool {
	key = strings.ToLower(key)
	return key == "salamander" || key == "outbound_yaml" || key == "acl_yaml" || strings.Contains(key, "password") || strings.Contains(key, "private_key") || key == "header_protection_key" || strings.Contains(key, "token") || strings.Contains(key, "authorization") || strings.Contains(key, "cookie") || strings.Contains(key, "secret") || strings.Contains(key, "api_key")
}
func publicInstallationInput(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for k, item := range v {
			if secretInputKey(k) {
				v[k] = ""
			} else {
				v[k] = publicInstallationInput(item)
			}
		}
	case []any:
		for n, item := range v {
			v[n] = publicInstallationInput(item)
		}
	}
	return value
}
func retainInputSecrets(previous, current any) any {
	switch v := current.(type) {
	case map[string]any:
		old, _ := previous.(map[string]any)
		for key, value := range v {
			if secretInputKey(key) && (value == "" || value == nil) {
				v[key] = old[key]
			} else {
				v[key] = retainInputSecrets(old[key], value)
			}
		}
	case []any:
		old, _ := previous.([]any)
		for n, value := range v {
			if n < len(old) {
				v[n] = retainInputSecrets(old[n], value)
			}
		}
	}
	return current
}
func validateInstallationInput(kind string, in map[string]any) error {
	kind = strings.Replace(kind, ".reinstall", ".install", 1)
	raw, _ := json.Marshal(in)
	var common struct {
		Name   string                        `json:"node_name"`
		Region string                        `json:"region"`
		Host   string                        `json:"ssh_host"`
		Port   int                           `json:"ssh_port"`
		Mode   provisioning.OutgoingIPv6Mode `json:"outgoing_ipv6"`
	}
	if err := json.Unmarshal(raw, &common); err != nil {
		return err
	}
	if err := model.ValidateName("node_name", common.Name); err != nil {
		return err
	}
	if _, err := provisioning.NormalizeServerRegion(common.Region); err != nil {
		return err
	}
	if _, err := provisioning.NormalizeServerIP(common.Host); err != nil {
		return err
	}
	if common.Port < 1 || common.Port > 65535 {
		return errors.New("SSH port must be between 1 and 65535")
	}
	if err := common.Mode.Validate(); err != nil {
		return err
	}
	settings, _ := json.Marshal(in["settings"])
	switch kind {
	case "hysteria2.install":
		var c hyconfig.Config
		if err := json.Unmarshal(settings, &c); err != nil {
			return err
		}
		return hyconfig.Validate(c)
	case "shoes.install":
		_, err := shoesconfig.Decode(settings)
		return err
	case "masque.install":
		var c masqueconfig.Config
		if err := json.Unmarshal(settings, &c); err != nil {
			return err
		}
		return masqueconfig.Validate(c)
	case "amneziawg.install":
		var c awgsettings.Input
		if err := json.Unmarshal(settings, &c); err != nil {
			return err
		}
		_, err := c.Apply(model.AmneziaWGNodeConfig{ServerPrivateKey: "installer-generated", ServerPublicKey: "installer-generated", HeaderProtectionKey: "installer-generated"})
		return err
	}
	return errors.New("unsupported installation input")
}
func (a *App) editedPreflight(kind string, raw []byte) (preflight.Installation, error) {
	switch kind {
	case "hysteria2.install":
		var in hysteria.Hysteria2Request
		if err := json.Unmarshal(raw, &in); err != nil {
			return preflight.Installation{}, err
		}
		return a.planHysteriaInstallation(in), nil
	case "amneziawg.install":
		var in amnezia.AWGRequest
		if err := json.Unmarshal(raw, &in); err != nil {
			return preflight.Installation{}, err
		}
		return a.planAWGInstallation(in), nil
	case "shoes.install":
		var in shoes.InstallRequest
		if err := json.Unmarshal(raw, &in); err != nil {
			return preflight.Installation{}, err
		}
		return a.planShoesInstallation(in), nil
	case "masque.install":
		var in masque.InstallRequest
		if err := json.Unmarshal(raw, &in); err != nil {
			return preflight.Installation{}, err
		}
		return a.planMasqueInstallation(in), nil
	default:
		return preflight.Installation{}, errors.New("unsupported installation")
	}
}

func (a *App) installationInput(w http.ResponseWriter, r *http.Request) {
	if _, ok := adminauth.Authorize(r.Context(), adminauth.PermissionNodesWrite); !ok {
		httpx.Error(w, 403, "permission denied")
		return
	}
	id, ok := httpx.ParseUUID(w, chi.URLParam(r, "id"))
	if !ok {
		return
	}
	st, ok := a.operations.(installationInputStore)
	if !ok {
		httpx.Error(w, 503, "Installation settings unavailable")
		return
	}
	op, m, err := st.InstallationInput(r.Context(), id)
	if err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	registered, nodeErr := a.store.GetNode(op.NodeID)
	if nodeErr != nil && !errors.Is(nodeErr, storageerrors.ErrNotFound) {
		httpx.StoreError(w, nodeErr)
		return
	}
	if r.Method == http.MethodGet {
		raw, access, err := operations.InstallationInput(m)
		if err != nil {
			httpx.Error(w, 409, err.Error())
			return
		}
		var input map[string]any
		_ = json.Unmarshal(raw, &input)
		for key := range input {
			if !editableInstallationFields[key] {
				delete(input, key)
			}
		}
		if access != nil {
			input["bootstrap_user"] = access.User
		} else {
			input["bootstrap_user"] = "root"
		}
		input["bootstrap_password"] = ""
		if nodeErr == nil {
			input["node_name"], input["region"] = registered.Name, registered.Region
		}
		var config *AmneziaSettings
		if strings.HasPrefix(op.Kind, "amneziawg.") && input["settings"] == nil {
			_, e := operations.EditInstallationSeed(m, func(seed json.RawMessage) (json.RawMessage, error) {
				var state struct {
					Config model.AmneziaWGNodeConfig `json:"config"`
				}
				if err := json.Unmarshal(seed, &state); err != nil {
					return nil, err
				}
				value := AmneziaSettingsItem(state.Config)
				config = &value
				return seed, nil
			})
			if e != nil {
				httpx.Error(w, 409, e.Error())
				return
			}
		}
		if strings.HasPrefix(op.Kind, "shoes.") {
			if settings, ok := input["settings"].(map[string]any); ok {
				password, _ := settings["salamander"].(string)
				input["obfs_enabled"] = password != ""
				delete(settings, "local_http")
				delete(settings, "bind_ipv4_only")
			}
		}
		w.Header().Set("Cache-Control", "no-store")
		httpx.JSON(w, 200, map[string]any{"kind": op.Kind, "attempt_id": op.AttemptID, "bootstrap_editable": access != nil, "ufw_editable": strings.HasSuffix(m.Type, ".bootstrap"), "registered": nodeErr == nil, "config": config, "input": publicInstallationInput(input)})
		return
	}
	var request struct {
		AttemptID util.UUID      `json:"attempt_id"`
		Input     map[string]any `json:"input"`
	}
	if !httpx.DecodeStrict(w, r, &request) {
		return
	}
	for key := range request.Input {
		if !editableInstallationFields[key] {
			httpx.Error(w, 400, "Unknown installation setting: "+key)
			return
		}
	}
	current, access, err := operations.InstallationInput(m)
	if err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	var old map[string]any
	if err = json.Unmarshal(current, &old); err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	previous, _ := old["enable_ufw"].(bool)
	chosen, sent := request.Input["enable_ufw"]
	changed := sent && chosen != previous
	if sent {
		if _, valid := chosen.(bool); !valid {
			httpx.Error(w, 400, "Invalid UFW activation choice")
			return
		}
	}
	if changed || r.URL.Query().Get("check") == "1" {
		if access == nil || !strings.HasSuffix(m.Type, ".bootstrap") || request.AttemptID != op.AttemptID {
			httpx.Error(w, 409, "The UFW choice is locked for this installation stage")
			return
		}
		old["bootstrap_user"], old["bootstrap_password"] = access.User, access.Password
		for key, value := range request.Input {
			if key == "bootstrap_password" && value == "" {
				continue
			}
			old[key] = retainInputSecrets(old[key], value)
		}
		raw, _ := json.Marshal(old)
		binding := struct {
			Attempt util.UUID
			Input   json.RawMessage
		}{request.AttemptID, raw}
		if r.URL.Query().Get("check") == "1" {
			plan, err := a.editedPreflight(strings.Replace(op.Kind, ".reinstall", ".install", 1), raw)
			if err != nil {
				httpx.Error(w, 400, err.Error())
				return
			}
			a.writeInstallationCheck(w, r, plan, binding)
			return
		}
		if !a.acceptInstallationCheck(w, r, binding) {
			return
		}
	}
	reviewedMessage := m
	err = st.EditInstallationInput(r.Context(), id, request.AttemptID, func(kind string, m queue.Message) (queue.Message, error) {
		kind = strings.Replace(kind, ".reinstall", ".install", 1)
		if !bytes.Equal(m.Payload, reviewedMessage.Payload) {
			return m, errors.New("Installation settings changed; reload settings")
		}
		updated, err := operations.EditInstallationInput(m, func(raw json.RawMessage, access *provisioning.SSHConfig) (json.RawMessage, error) {
			var input map[string]any
			if err := json.Unmarshal(raw, &input); err != nil {
				return nil, err
			}
			if access == nil {
				if password, _ := request.Input["bootstrap_password"].(string); password != "" {
					return nil, errors.New("Bootstrap is complete; its password cannot change management access")
				}
			}
			if nodeErr == nil {
				// Registration identity and managing SSH access have their own editor.
				if name, ok := request.Input["node_name"]; ok && name != registered.Name {
					return nil, errors.New("Имя зарегистрированной ноды изменяется отдельно от установки")
				}
				if region, ok := request.Input["region"]; ok && region != registered.Region {
					return nil, errors.New("Регион зарегистрированной ноды изменяется отдельно от установки")
				}
			}
			if kind == "shoes.install" {
				prev, _ := input["settings"].(map[string]any)
				if next, ok := request.Input["settings"].(map[string]any); ok {
					for _, key := range []string{"local_http", "bind_ipv4_only"} {
						delete(next, key)
						if val, ok := prev[key]; ok {
							next[key] = val
						}
					}
				}
			}
			for key, value := range request.Input {
				input[key] = retainInputSecrets(input[key], value)
			}
			if kind == "hysteria2.install" {
				var c hyconfig.Config
				data, _ := json.Marshal(input["settings"])
				if err := json.Unmarshal(data, &c); err != nil {
					return nil, err
				}
				input["obfs_enabled"] = c.Obfs.Type != "off"
				input["obfs_type"] = c.Obfs.Type
			}
			if kind == "amneziawg.install" {
				var c awgsettings.Input
				data, _ := json.Marshal(input["settings"])
				if err := json.Unmarshal(data, &c); err != nil {
					return nil, err
				}
				config, err := c.Apply(model.AmneziaWGNodeConfig{HeaderProtectionKey: "installer-generated"})
				if err != nil {
					return nil, err
				}
				input["endpoint_host"], input["listen_port"], input["subnet"] = config.EndpointHost, config.ListenPort, config.ClientIPv4CIDR
			}
			if err := validateInstallationInput(kind, input); err != nil {
				return nil, err
			}
			if access != nil {
				access.Host, _ = input["ssh_host"].(string)
				if port, ok := input["ssh_port"].(float64); ok {
					access.Port = int(port)
				}
				if user, _ := input["bootstrap_user"].(string); user != "" {
					access.User = user
				}
				if password, _ := input["bootstrap_password"].(string); password != "" {
					access.Password = password
				}
			}
			delete(input, "bootstrap_password")
			delete(input, "bootstrap_user")
			// Retain the explicit package-upgrade decision for bootstrap/system adapters.
			return json.Marshal(input)
		})
		if err != nil || !changed {
			return updated, err
		}
		return operations.ApplyReviewedInstallation(updated, provisioning.AcceptedSnapshot(r.Context()), provisioning.AcceptedPackagePlan(r.Context()))

	})
	if err != nil {
		httpx.Error(w, 409, err.Error())
		return
	}
	a.recordAudit(r, auditsvc.Event{Action: "nodes.installation.settings", EntityType: "node_operation", EntityID: id})
	httpx.JSON(w, 200, map[string]bool{"saved": true})
}
