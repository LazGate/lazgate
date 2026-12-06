package masque

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

func (i *Installer) refreshInstallation(s *installState) error {
	access, err := provisioning.CurrentInstallationAccess(i.store, s.NodeID, s.InstanceID, s.InstallationID, provisioning.SSHConfig{Host: s.Input.SSHHost, Port: s.Input.SSHPort, User: "lazgate-masque-agent", PrivateKey: s.SSHKey}, s.Replaces)
	if err != nil {
		return err
	}
	s.Input.SSHHost, s.Input.SSHPort, s.SSHKey = access.Host, access.Port, access.PrivateKey
	if s.InputEdited {
		return i.publishInstallationInput(s)
	}
	st, ok := i.store.(interface {
		GetMasqueNodeConfig(util.UUID) (model.MasqueNodeConfig, error)
	})
	if !ok {
		return nil
	}
	c, err := st.GetMasqueNodeConfig(s.NodeID)
	if errors.Is(err, storageerrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = json.Unmarshal([]byte(c.SettingsJSON), &s.Input.Settings); err != nil {
		return err
	}
	s.Input.PublicDomain = c.EndpointHost
	s.ClientCA.CertificatePEM, s.ClientCA.PrivateKeyPEM = c.ClientCAPEM, c.ClientCAKeyPEM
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
	return nil
}

func (i *Installer) RefreshInstallationSeed(raw json.RawMessage) (json.RawMessage, error) {
	var state installState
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
