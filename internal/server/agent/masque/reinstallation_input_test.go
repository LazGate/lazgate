package masque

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
	config model.MasqueNodeConfig
	writes int
}

func (s *newSeedStore) GetMasqueNodeConfig(util.UUID) (model.MasqueNodeConfig, error) {
	return s.config, nil
}
func (s *newSeedStore) UpdateMasqueNodeConfig(c model.MasqueNodeConfig, _ int64, _ []model.MasqueConnectionMaterial, _ *provisioning.NetworkSettings) error {
	s.writes++
	s.config = c
	return nil
}
func (s *newSeedStore) SaveNodeNetworkSettings(context.Context, util.UUID, *provisioning.NetworkSettings) error {
	s.writes++
	return nil
}
func (s *newSeedStore) ListMasqueConfigSources(util.UUID) ([]model.MasqueConfigSource, error) {
	return nil, nil
}
func TestNewReinstallationDiscardsHistoricalInputAuthority(t *testing.T) {
	key, _, err := provisioning.GenerateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	current := model.MasqueNodeConfig{ConfigVersionMS: 7, EndpointHost: "current.example", SettingsJSON: `{"listeners":[{"port":8443}]}`, ClientCAPEM: "current-ca", ClientCAKeyPEM: "current-key"}
	st := &newSeedStore{config: current}
	i := Installer{store: st}
	historical := installState{InputEdited: true}
	historical.SSHKey = key
	historical.InstallationID = util.New()
	historical.Input.PublicDomain = "historical.example"
	raw, err := json.Marshal(historical)
	if err != nil {
		t.Fatal(err)
	}
	refreshed, err := i.RefreshInstallationSeed(raw)
	if err != nil {
		t.Fatal(err)
	}
	var got installState
	if err = json.Unmarshal(refreshed, &got); err != nil {
		t.Fatal(err)
	}
	if got.InputEdited || got.Input.PublicDomain != "current.example" || len(got.Input.Settings.Listeners) != 1 || got.Input.Settings.Listeners[0].Port != 8443 || got.ClientCA.PrivateKeyPEM != "current-key" || st.writes != 0 || !reflect.DeepEqual(st.config, current) {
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
