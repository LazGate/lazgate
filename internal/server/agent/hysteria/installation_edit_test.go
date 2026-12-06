package hysteria

import (
	"encoding/json"
	"laz/internal/common/digest"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"reflect"
	"testing"
)

type editedInstallationStore struct {
	networkRefreshStore
	config model.Hysteria2NodeConfig
	writes int
}

func (s *editedInstallationStore) GetHysteria2NodeConfig(util.UUID) (model.Hysteria2NodeConfig, error) {
	return s.config, nil
}
func (s *editedInstallationStore) GetHysteriaFileSetManifest(digest.SHA256) (string, error) {
	return "", nil
}
func (s *editedInstallationStore) ListHysteria2ConfigSources(util.UUID) ([]model.Hysteria2ConfigSource, error) {
	return nil, nil
}
func (s *editedInstallationStore) UpdateHysteria2NodeConfig(c model.Hysteria2NodeConfig, expected int64, _ *provisioning.NetworkSettings) error {
	s.config = c
	s.writes++
	return nil
}
func TestEditedRegisteredInstallationRemainsDesiredAndRequiresACK(t *testing.T) {
	key, _, err := provisioning.GenerateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	st := &editedInstallationStore{config: model.Hysteria2NodeConfig{ConfigVersionMS: 1, AppliedConfigVersionMS: 1, EndpointHost: "old.example", EndpointPort: 443}}
	i := Installer{store: st}
	s := InstallState{InputEdited: true, PrivateKey: key, PublicDomain: "new.example"}
	s.Input.PublicDomain = "new.example"
	s.Input.HysteriaPort = 8443
	for range 2 {
		if err := i.refreshInstallation(&s); err != nil {
			t.Fatal(err)
		}
	}
	if s.Input.PublicDomain != "new.example" || st.config.EndpointHost != "new.example" || st.config.EndpointPort != 8443 || st.writes != 1 || st.config.AppliedConfigVersionMS == st.config.ConfigVersionMS {
		t.Fatal("edited input lost or acknowledged without VPS", st.writes)
	}
}

func TestNewReinstallationDiscardsHistoricalInputAuthority(t *testing.T) {
	key, _, err := provisioning.GenerateSSHKey()
	if err != nil {
		t.Fatal(err)
	}
	current := model.Hysteria2NodeConfig{ConfigVersionMS: 7, AppliedConfigVersionMS: 7, EndpointHost: "current.example", EndpointPort: 8443}
	st := &editedInstallationStore{config: current}
	i := Installer{store: st}
	historical := InstallState{InputEdited: true, PrivateKey: key, PublicDomain: "historical.example", InstallationID: util.New()}
	historical.Input.PublicDomain = "historical.example"
	historical.Input.HysteriaPort = 443
	raw, err := json.Marshal(historical)
	if err != nil {
		t.Fatal(err)
	}
	refreshed, err := i.RefreshInstallationSeed(raw)
	if err != nil {
		t.Fatal(err)
	}
	var got InstallState
	if err = json.Unmarshal(refreshed, &got); err != nil {
		t.Fatal(err)
	}
	if got.InputEdited || got.PublicDomain != "current.example" || got.Input.PublicDomain != "current.example" || got.Input.HysteriaPort != 8443 || st.writes != 0 || !reflect.DeepEqual(st.config, current) {
		t.Fatal("new preparation published or retained historical input")
	}
	// The seed constructor also fences direct callers, including unregistered nodes.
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
