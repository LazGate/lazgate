package masque

import (
	"context"
	"encoding/json"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/ddns"
	"laz/internal/server/common/model"
	"testing"
)

type networkRefreshStore struct {
	InstallStore
	network *provisioning.NetworkSettings
}

func (s networkRefreshStore) GetNode(util.UUID) (model.Node, error) {
	return model.Node{Name: "current"}, nil
}
func (s networkRefreshStore) GetNodeNetworkSettings(context.Context, util.UUID) (*provisioning.NetworkSettings, error) {
	return s.network, nil
}
func (s networkRefreshStore) SaveNodeNetworkSettings(context.Context, util.UUID, *provisioning.NetworkSettings) error {
	return nil
}
func (s networkRefreshStore) GetMasqueNodeConfig(util.UUID) (model.MasqueNodeConfig, error) {
	return model.MasqueNodeConfig{SettingsJSON: "{}"}, nil
}
func TestReinstallationUsesCurrentNetworkSelection(t *testing.T) {
	private, _, err := provisioning.GenerateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	st := networkRefreshStore{network: &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6Auto, DDNS: &ddns.Installation{IPv4: "auto", EntryID: util.New()}}}
	installer := Installer{store: st}
	s := installState{SSHKey: private}
	s.Input.DDNS = &ddns.Installation{IPv4: "192.0.2.1"}
	if err = installer.refreshInstallation(&s); err != nil {
		t.Fatal(err)
	}
	if s.Input.DDNS.EntryID != st.network.DDNS.EntryID || s.DDNSSelection.IPv4 != "auto" || s.Input.OutgoingIPv6 != provisioning.IPv6Auto {
		t.Fatal("stale network selection")
	}
	s.Input.DDNS.IPv4 = "192.0.2.2"
	if s.DDNSSelection.IPv4 != "auto" {
		t.Fatal("resolved IP replaced selection")
	}
}

func TestReinstallationRefreshPreservesResolvedDDNSAcrossSteps(t *testing.T) {
	private, _, err := provisioning.GenerateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	st := networkRefreshStore{network: &provisioning.NetworkSettings{OutgoingIPv6: provisioning.IPv6Auto, DDNS: &ddns.Installation{EntryID: util.New(), Subdomain: "vpn", IPMode: "v4", IPv4: "auto"}}}
	installer := Installer{store: st}
	s := installState{SSHKey: private}
	if err = installer.refreshInstallation(&s); err != nil {
		t.Fatal(err)
	}
	if err = provisioning.ResolveDDNSInventory(s.Input.DDNS, []byte(`[{"operstate":"UP","addr_info":[{"scope":"global","local":"8.8.8.8"}]}]`)); err != nil {
		t.Fatal(err)
	}
	if st.network.DDNS.IPv4 != "auto" {
		t.Fatal("resolution mutated saved preferences")
	}
	// Reload the checkpoint, then refresh immediately before DNS publication.
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	if err = installer.refreshInstallation(&s); err != nil {
		t.Fatal(err)
	}
	if s.Input.DDNS.IPv4 != "8.8.8.8" || s.DDNSSelection.IPv4 != "auto" {
		t.Fatal("refresh erased resolved IP", s.Input.DDNS, s.DDNSSelection)
	}
	nextSeed, err := installer.RefreshInstallationSeed(raw)
	if err != nil {
		t.Fatal(err)
	}
	var next map[string]json.RawMessage
	if err = json.Unmarshal(nextSeed, &next); err != nil {
		t.Fatal(err)
	}
	var input struct {
		DDNS *ddns.Installation `json:"ddns"`
	}
	if err = json.Unmarshal(next["input"], &input); err != nil {
		t.Fatal(err)
	}
	if input.DDNS == nil || input.DDNS.IPv4 != "auto" {
		t.Fatal("fresh reinstallation reused the old resolved address", input.DDNS)
	}
	st.network.DDNS.IPv4 = "1.1.1.1"
	if err = installer.refreshInstallation(&s); err != nil {
		t.Fatal(err)
	}
	if s.Input.DDNS.IPv4 != "1.1.1.1" || s.DDNSSelection.IPv4 != "1.1.1.1" {
		t.Fatal("changed preferences were ignored")
	}
}

func TestRefreshPreservesObservedOutgoingIPv6(t *testing.T) {
	for _, observed := range []bool{false, true} {
		s := installState{OutgoingIPv6: observed}
		i := Installer{store: networkRefreshStore{}}
		if err := i.refreshInstallation(&s); err != nil {
			t.Fatal(err)
		}
		if s.OutgoingIPv6 != observed {
			t.Fatal("observed IPv6 overwritten")
		}
	}
}
