package amnezia

import (
	"context"
	"encoding/json"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"reflect"
	"testing"
)

type newSeedStore struct {
	networkRefreshStore
	config model.AmneziaWGNodeConfig
	writes int
}

func (s *newSeedStore) GetAmneziaWGNodeConfig(util.UUID) (model.AmneziaWGNodeConfig, error) {
	return s.config, nil
}
func (s *newSeedStore) UpdateAmneziaWGNodeConfig(c model.AmneziaWGNodeConfig, _ int64, _ int, _ *provisioning.NetworkSettings) error {
	s.writes++
	s.config = c
	return nil
}
func (s *newSeedStore) SaveNodeNetworkSettings(context.Context, util.UUID, *provisioning.NetworkSettings) error {
	s.writes++
	return nil
}
func (s *newSeedStore) ListAmneziaWGConnectionMaterials(util.UUID) ([]model.AmneziaWGConnectionMaterial, error) {
	return nil, nil
}
func TestNewReinstallationDiscardsHistoricalInputAuthority(t *testing.T) {
	key, _, err := provisioning.GenerateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	current := model.AmneziaWGNodeConfig{ConfigVersionMS: 7, EndpointHost: "current.example", EndpointPort: 8443, ListenPort: 8443, ClientIPv4CIDR: "10.9.0.0/24", ServerPrivateKey: "current-key"}
	st := &newSeedStore{config: current}
	i := Installer{store: st}
	historical := AWGState{InputEdited: true}
	historical.Identity = InstallationIdentity{PrivateKey: key, InstallationID: util.New()}
	historical.Input.EndpointHost = "historical.example"
	historical.Input.ListenPort = 443
	historical.Config = model.AmneziaWGNodeConfig{EndpointHost: "historical.example", ListenPort: 443}
	raw, err := json.Marshal(historical)
	if err != nil {
		t.Fatal(err)
	}
	refreshed, err := i.RefreshInstallationSeed(raw)
	if err != nil {
		t.Fatal(err)
	}
	var got AWGState
	if err = json.Unmarshal(refreshed, &got); err != nil {
		t.Fatal(err)
	}
	if got.InputEdited || got.Input.EndpointHost != "current.example" || got.Input.ListenPort != 8443 || !reflect.DeepEqual(got.Config, current) || st.writes != 0 || !reflect.DeepEqual(st.config, current) {
		t.Fatal("new preparation published or retained historical input")
	}
	for _, seed := range []json.RawMessage{raw, refreshed} {
		_, m, e := ReinstallationSeed(util.New(), util.New(), seed)
		if e != nil {
			t.Fatal(e)
		}
		var job operations.BootstrapJob
		if e = json.Unmarshal(m.Payload, &job); e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(job.Seed, &got); e != nil {
			t.Fatal(e)
		}
		if got.InputEdited {
			t.Fatal("input authority crossed operation boundary")
		}
	}
}
