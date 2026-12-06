package hysteria

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/storageerrors"
)

func (i *Installer) refreshInstallation(s *InstallState) error {
	access, err := provisioning.CurrentInstallationAccess(i.store, s.NodeID, s.NodeInstanceID, s.InstallationID, provisioning.SSHConfig{Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: "lazgate-hysteria-agent", PrivateKey: s.PrivateKey}, s.Replaces)
	if err != nil {
		return err
	}
	s.Input.SSHHost, s.Input.SSHPort, s.PrivateKey = access.Host, access.Port, access.PrivateKey
	s.PublicKey, err = provisioning.SSHPublicKey(s.PrivateKey)
	if err != nil {
		return err
	}
	if s.InputEdited {
		return i.publishInstallationInput(s)
	}
	c, err := i.store.GetHysteria2NodeConfig(s.NodeID)
	if errors.Is(err, storageerrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if c.SettingsJSON != "" {
		if err = json.Unmarshal([]byte(c.SettingsJSON), &s.Input.Settings); err != nil {
			return err
		}
	}
	s.PublicDomain, s.Input.PublicDomain, s.Input.HysteriaPort = c.EndpointHost, c.EndpointHost, c.EndpointPort
	s.Input.ObfsEnabled, s.Input.ObfsType, s.ObfsPassword = c.ObfsEnabled, c.ObfsType, c.ObfsPassword
	s.Input.MasqueradeURL, s.Input.FileSetID = c.MasqueradeURL, c.MasqueradeFileSetID
	if node, e := i.store.GetNode(s.NodeID); e == nil {
		s.Input.NodeName, s.Input.Region = node.Name, node.Region
	} else {
		return e
	}
	if networkStore, ok := any(i.store).(provisioning.NetworkSettingsStore); ok {
		network, e := networkStore.GetNodeNetworkSettings(context.Background(), s.NodeID)
		if e != nil {
			return e
		}
		if network != nil {
			s.Input.OutgoingIPv6 = network.OutgoingIPv6
			provisioning.RefreshInstallationDDNS(&s.Input.DDNS, &s.DDNSSelection, network.DDNS)
		}
	}
	s.PublicKey, err = provisioning.SSHPublicKey(s.PrivateKey)
	if err != nil {
		return err
	}
	return nil
}

func (i *Installer) RefreshInstallationSeed(raw json.RawMessage) (json.RawMessage, error) {
	var state InstallState
	if err := json.Unmarshal(raw, &state); err != nil {
		return nil, err
	}
	// Edits belong to the source operation, never to a new reinstallation.
	// Clear before refreshing so preparation only reads current settings.
	state.InputEdited = false
	// A new reinstallation resolves automatic addresses again. Subsequent
	// refreshes of its checkpoint must preserve that operation's result.
	if selection := state.DDNSSelection; selection != nil {
		state.DDNSSelection = nil
		provisioning.RefreshInstallationDDNS(&state.Input.DDNS, &state.DDNSSelection, selection)
	}
	if err := i.refreshInstallation(&state); err != nil {
		return nil, err
	}
	return json.Marshal(state)
}
