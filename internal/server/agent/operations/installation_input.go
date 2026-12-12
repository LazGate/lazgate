package operations

import (
	"encoding/json"
	"errors"
	"laz/internal/common/queue"
	awgsettings "laz/internal/server/agent/amnezia/settings"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	"reflect"
	"strings"
)

// EditInstallationInput changes only user input. Execution identity, completed
// actions, certificates, resource IDs and the executor binding stay in place.
func EditInstallationInput(m queue.Message, edit func(json.RawMessage, *provisioning.SSHConfig) (json.RawMessage, error)) (queue.Message, error) {
	if strings.HasPrefix(m.Type, "reinstall.") {
		var p Reinstallation
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return m, err
		}
		inner, err := EditInstallationInput(p.Inner, edit)
		if err != nil {
			return m, err
		}
		p.Inner = inner
		if m.Type == ReinstallAccess {
			_, access, e := InstallationInput(inner)
			if e != nil {
				return m, e
			}
			if access != nil {
				p.Access = *access
			}
		}
		m.Payload, err = json.Marshal(p)
		return m, err
	}
	if IsInstallPreparation(m.Type) {
		var p InstallSystemState
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return m, err
		}
		next, err := EditInstallationInput(p.Next, edit)
		if err != nil {
			return m, err
		}
		p.Next = next
		// Address updates still have to pass the VPS operation-marker check.
		input, _, err := InstallationInput(next)
		if err != nil {
			return m, err
		}
		var address struct {
			Host string `json:"ssh_host"`
			Port int    `json:"ssh_port"`
		}
		_ = json.Unmarshal(input, &address)
		p.Host, p.Port = address.Host, address.Port
		var edited map[string]json.RawMessage
		_ = json.Unmarshal(input, &edited)
		if upgrade, ok := edited["allow_package_upgrade"]; ok {
			if err := json.Unmarshal(upgrade, &p.Upgrade); err != nil {
				return m, err
			}
		}
		m.Payload, err = json.Marshal(p)
		return m, err
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(m.Payload, &envelope); err != nil {
		return m, err
	}
	var access *provisioning.SSHConfig
	raw := m.Payload
	key := ""
	if strings.HasSuffix(m.Type, ".bootstrap") {
		key = "seed"
		var p BootstrapJob
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return m, err
		}
		access = &p.Access
		raw = p.Seed
	} else if v, ok := envelope["state"]; ok {
		key = "state"
		raw = v
	}
	var state map[string]json.RawMessage
	if err := json.Unmarshal(raw, &state); err != nil {
		return m, err
	}
	input, ok := state["input"]
	if !ok {
		return m, errors.New("installation input is unavailable")
	}
	var original map[string]json.RawMessage
	if err := json.Unmarshal(input, &original); err != nil {
		return m, err
	}
	selection, selected := state["ddns_selection"]
	if selected {
		original["ddns"] = selection
		input, _ = json.Marshal(original)
	}
	changed, err := edit(input, access)
	if err != nil {
		return m, err
	}
	var oldValue, newValue any
	_ = json.Unmarshal(input, &oldValue)
	_ = json.Unmarshal(changed, &newValue)
	if !reflect.DeepEqual(oldValue, newValue) {
		state["input_edited"] = json.RawMessage("true")
	}
	state["input"] = changed
	var edited map[string]json.RawMessage
	if err := json.Unmarshal(changed, &edited); err != nil {
		return m, err
	}
	if choiceRaw, ok := edited["ddns"]; ok {
		state["ddns_selection"] = choiceRaw
		var before, after any
		_ = json.Unmarshal(original["ddns"], &before)
		_ = json.Unmarshal(choiceRaw, &after)
		var oldInput, oldFields map[string]json.RawMessage
		_ = json.Unmarshal(raw, &oldInput)
		_ = json.Unmarshal(oldInput["input"], &oldFields)
		if selected && reflect.DeepEqual(before, after) {
			edited["ddns"] = oldFields["ddns"]
		} else {
			var previous, choice, next *ddns.Installation
			_ = json.Unmarshal(original["ddns"], &choice)
			_ = json.Unmarshal(oldFields["ddns"], &previous)
			_ = json.Unmarshal(edited["ddns"], &next)
			// Discovery describes the same SSH target, not a particular DNS provider.
			if next != nil && previous != nil && choice != nil && string(original["ssh_host"]) == string(edited["ssh_host"]) {
				if next.IPv4 == "auto" && choice.IPv4 == "auto" && ddns.PublicIP(previous.IPv4, true) {
					next.IPv4 = previous.IPv4
				}
				if next.IPv6 == "auto" && choice.IPv6 == "auto" && ddns.PublicIP(previous.IPv6, false) {
					next.IPv6 = previous.IPv6
				}
				edited["ddns"], _ = json.Marshal(next)
			}
		}
		state["input"], _ = json.Marshal(edited)
	} else {
		delete(state, "ddns_selection")
	}
	if strings.HasPrefix(m.Type, "awg.") || strings.HasPrefix(m.Type, "amneziawg.") {
		if settings, ok := edited["settings"]; ok && string(settings) != "null" {
			var config model.AmneziaWGNodeConfig
			if raw, exists := state["config"]; exists {
				if err := json.Unmarshal(raw, &config); err != nil {
					return m, err
				}
			}
			var input awgsettings.Input
			if err := json.Unmarshal(settings, &input); err != nil {
				return m, err
			}
			config, err = input.Apply(config)
			if err != nil {
				return m, err
			}
			state["config"], err = json.Marshal(config)
			if err != nil {
				return m, err
			}
		}
	}
	if access != nil {
		if upgrade, ok := edited["allow_package_upgrade"]; ok {
			envelope["upgrade"] = upgrade
		}
	}
	// Hysteria keeps the endpoint outside input as well.
	if _, ok = state["public_domain"]; ok {
		var in map[string]json.RawMessage
		_ = json.Unmarshal(changed, &in)
		state["public_domain"] = in["public_domain"]
		var settings map[string]json.RawMessage
		_ = json.Unmarshal(in["settings"], &settings)
		var obfs map[string]json.RawMessage
		_ = json.Unmarshal(settings["obfs"], &obfs)
		if password, ok := obfs["password"]; ok {
			state["obfs_password"] = password
		}
	}
	raw, err = json.Marshal(state)
	if err != nil {
		return m, err
	}
	if key != "" {
		envelope[key] = raw
		if access != nil {
			envelope["access"], _ = json.Marshal(access)
		}
		raw, err = json.Marshal(envelope)
	}
	m.Payload = raw
	return m, err
}
func InstallationInput(m queue.Message) (json.RawMessage, *provisioning.SSHConfig, error) {
	var input json.RawMessage
	var access *provisioning.SSHConfig
	_, err := EditInstallationInput(m, func(raw json.RawMessage, a *provisioning.SSHConfig) (json.RawMessage, error) {
		input = append([]byte(nil), raw...)
		access = a
		return raw, nil
	})
	if err == nil {
		var state map[string]json.RawMessage
		_ = json.Unmarshal(m.Payload, &state)
		if upgrade, ok := state["upgrade"]; ok {
			var fields map[string]json.RawMessage
			if json.Unmarshal(input, &fields) == nil {
				fields["allow_package_upgrade"] = upgrade
				input, err = json.Marshal(fields)
			}
		}
	}
	return input, access, err
}

// EditInstallationSeed is an internal typed-adapter boundary, never exposed as
// arbitrary checkpoint replacement in the API.
func EditInstallationSeed(m queue.Message, edit func(json.RawMessage) (json.RawMessage, error)) (queue.Message, error) {
	if strings.HasPrefix(m.Type, "reinstall.") {
		var p Reinstallation
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return m, err
		}
		inner, err := EditInstallationSeed(p.Inner, edit)
		if err != nil {
			return m, err
		}
		p.Inner = inner
		m.Payload, err = json.Marshal(p)
		return m, err
	}
	if IsInstallPreparation(m.Type) {
		var p InstallSystemState
		if err := json.Unmarshal(m.Payload, &p); err != nil {
			return m, err
		}
		next, err := EditInstallationSeed(p.Next, edit)
		if err != nil {
			return m, err
		}
		p.Next = next
		m.Payload, err = json.Marshal(p)
		return m, err
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(m.Payload, &envelope); err != nil {
		return m, err
	}
	key := ""
	if strings.HasSuffix(m.Type, ".bootstrap") {
		key = "seed"
	} else if _, ok := envelope["state"]; ok {
		key = "state"
	}
	raw := m.Payload
	if key != "" {
		raw = envelope[key]
	}
	changed, err := edit(raw)
	if err != nil {
		return m, err
	}
	if key != "" {
		envelope[key] = changed
		changed, err = json.Marshal(envelope)
	}
	m.Payload = changed
	return m, err
}

// ApplyReviewedInstallation replaces the reviewed facts only before bootstrap.
// Reinstallations keep their regular wrapper and the original operation identity.
func ApplyReviewedInstallation(m queue.Message, snapshot *provisioning.ServerSnapshot, plan *provisioning.PackagePlan) (queue.Message, error) {
	if snapshot == nil || !strings.HasSuffix(m.Type, ".bootstrap") {
		return m, errors.New("missing bootstrap firewall review")
	}
	if strings.HasPrefix(m.Type, ReinstallPrefix) {
		var wrapper Reinstallation
		if err := json.Unmarshal(m.Payload, &wrapper); err != nil {
			return m, err
		}
		inner, err := ApplyReviewedInstallation(wrapper.Inner, snapshot, plan)
		if err != nil {
			return m, err
		}
		wrapper.Inner = inner
		m.Payload, err = json.Marshal(wrapper)
		return m, err
	}
	var job BootstrapJob
	if err := json.Unmarshal(m.Payload, &job); err != nil {
		return m, err
	}
	job.Snapshot, job.Plan = snapshot, plan
	var seed struct {
		Input struct {
			Upgrade *bool `json:"allow_package_upgrade"`
		} `json:"input"`
	}
	if err := json.Unmarshal(job.Seed, &seed); err != nil {
		return m, err
	}
	if seed.Input.Upgrade != nil {
		job.Upgrade = *seed.Input.Upgrade
	}
	var err error
	m.Payload, err = json.Marshal(job)
	return m, err
}
