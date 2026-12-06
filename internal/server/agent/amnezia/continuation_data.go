package amnezia

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/storageerrors"
)

func (i *Installer) refreshInstallation(s *AWGState) error {
	access, err := provisioning.CurrentInstallationAccess(i.store, s.Identity.NodeID, s.Identity.NodeInstanceID, s.Identity.InstallationID, provisioning.SSHConfig{Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: awgAdmin, PrivateKey: s.Identity.PrivateKey}, s.Replaces)
	if err != nil {
		return err
	}
	s.Input.SSHHost, s.Input.SSHPort, s.Identity.PrivateKey = access.Host, access.Port, access.PrivateKey
	s.Identity.PublicKey, err = provisioning.SSHPublicKey(s.Identity.PrivateKey)
	if err != nil {
		return err
	}
	if s.InputEdited {
		return i.publishInstallationInput(s)
	}
	st, ok := i.store.(awgStore)
	if !ok {
		return nil
	}
	c, err := st.GetAmneziaWGNodeConfig(s.Identity.NodeID)
	if errors.Is(err, storageerrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	s.Config = c
	s.InitialConfiguration = true
	s.Input.EndpointHost, s.Input.ListenPort, s.Input.Subnet = c.EndpointHost, c.ListenPort, c.ClientIPv4CIDR
	s.Input.Settings = nil // The complete saved configuration is authoritative.
	if node, e := i.store.GetNode(s.Identity.NodeID); e == nil {
		s.Input.NodeName, s.Input.Region = node.Name, node.Region
	} else {
		return e
	}
	if networkStore, ok := any(i.store).(provisioning.NetworkSettingsStore); ok {
		network, e := networkStore.GetNodeNetworkSettings(context.Background(), s.Identity.NodeID)
		if e != nil {
			return e
		}
		if network != nil {
			s.Input.OutgoingIPv6 = network.OutgoingIPv6
			provisioning.RefreshInstallationDDNS(&s.Input.DDNS, &s.DDNSSelection, network.DDNS)
		}
	}
	s.Identity.PublicKey, err = provisioning.SSHPublicKey(s.Identity.PrivateKey)
	if err != nil {
		return err
	}
	return nil
}

func (i *Installer) RefreshInstallationSeed(raw json.RawMessage) (json.RawMessage, error) {
	var state AWGState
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
