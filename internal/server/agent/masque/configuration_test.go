package masque

import (
	"context"
	"encoding/json"
	"laz/internal/common/managedweb"
	cfg "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
	agentprotocol "laz/internal/server/agent/common"
	"laz/internal/server/agent/masque/native"
	"laz/internal/server/agent/masque/settings"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
	"laz/internal/server/common/pki"
	store "laz/internal/server/storage"
	"laz/internal/server/subscriptions"
	"path/filepath"
	"testing"
	"time"
)

func TestPublishAuthenticationAndProfiles(t *testing.T) {
	raw, err := store.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := store.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	node, err := st.CreateNode(model.Node{Name: "Masque", Type: model.NodeTypeNativeMasque})
	if err != nil {
		t.Fatal(err)
	}
	user, err := st.CreateUser(model.User{Username: "User", DisplayName: "User"})
	if err != nil {
		t.Fatal(err)
	}
	ca, err := pki.NewAuthority("CA", time.Now(), time.Now().AddDate(10, 0, 0))
	if err != nil {
		t.Fatal(err)
	}
	config := cfg.Defaults()
	b, _ := json.Marshal(config)
	c, err := st.CreateMasqueNodeConfig(model.MasqueNodeConfig{NodeID: node.ID, EndpointHost: "vpn.example.com", SettingsJSON: string(b), ClientCAPEM: ca.CertificatePEM, ClientCAKeyPEM: ca.PrivateKeyPEM})
	if err != nil {
		t.Fatal(err)
	}
	id := util.New()
	m, err := settings.NewMaterial(c, id, func() (string, error) { return "test-password", nil })
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{ExpectedNodeConfigVersionMS: c.ConfigVersionMS, Connection: model.Connection{ID: id, Name: "Phone", UserID: user.ID, NodeID: node.ID, Protocol: model.ProtocolMasque}, MasqueMaterial: &m})
	if err != nil {
		t.Fatal(err)
	}
	originalVersion := bundle.Connection.DesiredVersionMS
	op := SettingsOperation{Store: st}
	for _, mode := range []cfg.AuthMode{cfg.ClientCertificate, cfg.Basic} {
		previous := c
		config.AuthMode = mode
		b, _ = json.Marshal(config)
		c.SettingsJSON = string(b)
		c.ConfigVersionMS++
		p := operations.SettingsUpdate{NodeID: node.ID, Masque: &c, PreviousMasque: &previous}
		reason, err := op.Publish(p)
		if err != nil || reason != "" {
			t.Fatal(reason, err)
		}
		sources, err := st.ListMasqueConfigSources(node.ID)
		if err != nil || len(sources) != 1 {
			t.Fatal(sources, err)
		}
		m = sources[0].Material
		if mode == cfg.ClientCertificate && (m.Password != "" || m.PasswordHash != "" || len(m.PublicKeySPKI) == 0 || m.CertificatePEM == "") {
			t.Fatal("incomplete certificate switch")
		}
		if mode == cfg.Basic && (m.Password == "" || m.PasswordHash == "" || len(m.PublicKeySPKI) != 0 || m.PrivateKeyPEM != "") {
			t.Fatal("incomplete Basic switch")
		}
		rows, err := st.ListMasqueSyncConnections(context.Background(), node.ID, agentprotocol.Query{PageSize: 1000})
		if err != nil || len(rows) != 1 {
			t.Fatal(rows, err)
		}
		current, err := st.GetConnection(id)
		if err != nil || current.DesiredVersionMS <= originalVersion {
			t.Fatal(current, err)
		}
		originalVersion = current.DesiredVersionMS
		savedPassword := m.Password
		savedKey := m.PrivateKeyPEM
		if reason, err = op.Publish(p); err != nil || reason != "" {
			t.Fatal(reason, err)
		}
		sources, err = st.ListMasqueConfigSources(node.ID)
		if err != nil || sources[0].Material.Password != savedPassword || sources[0].Material.PrivateKeyPEM != savedKey {
			t.Fatal("retry rotated credentials", err)
		}
		stored, err := st.GetMasqueNodeConfig(node.ID)
		if err != nil || stored.SettingsJSON != c.SettingsJSON || stored.ClientCAKeyPEM != ca.PrivateKeyPEM {
			t.Fatal(stored, err)
		}
		catalog, err := subscriptions.Representations(model.ProtocolMasque, stored.SettingsJSON)
		if err != nil {
			t.Fatal(err)
		}
		active := map[model.ConfigKind]int{}
		for _, choice := range catalog {
			connection, e := st.GetConnection(sources[0].Material.ConnectionID)
			if e != nil {
				t.Fatal(e)
			}
			exported, e := subscriptions.NewExporter(st).Build(connection.UserID, connection.ID, choice.ID, "")
			if e != nil || exported.Body == "" {
				t.Fatal("export failed", e)
			}
			active[choice.Kind]++
		}
		if active[model.ConfigAppleRelay] != 1 || (active[model.ConfigMasqueJSON] == 1) != (mode == cfg.Basic) {
			t.Fatal("incorrect available profile set", active)
		}
	}
}

func TestReinstallationPublishesObservedIPv6AndKeepsCA(t *testing.T) {
	raw, err := store.OpenSQLite(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer raw.Close()
	st, err := store.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	node, err := st.CreateNode(model.Node{Name: "Masque", Type: model.NodeTypeNativeMasque})
	if err != nil {
		t.Fatal(err)
	}
	config := cfg.Defaults()
	body, _ := json.Marshal(config)
	_, err = st.CreateMasqueNodeConfig(model.MasqueNodeConfig{NodeID: node.ID, EndpointHost: "vpn.example.com", SettingsJSON: string(body), ClientCAPEM: "same-ca", ClientCAKeyPEM: "same-key"})
	if err != nil {
		t.Fatal(err)
	}
	i := Installer{store: st}
	s := installState{NodeID: node.ID, Replaces: util.New(), Input: InstallRequest{PublicDomain: "vpn.example.com", Settings: config}}
	for _, observed := range []bool{true, false} {
		s.OutgoingIPv6 = observed
		if err = i.publishInstallationInput(&s); err != nil {
			t.Fatal(err)
		}
		current, e := st.GetMasqueNodeConfig(node.ID)
		if e != nil || current.OutgoingIPv6 != observed || current.ClientCAKeyPEM != "same-key" {
			t.Fatal("wrong network result or lost CA", e)
		}
		if err = i.publishInstallationInput(&s); err != nil {
			t.Fatal(err)
		}
		replay, _ := st.GetMasqueNodeConfig(node.ID)
		if replay.ConfigVersionMS != current.ConfigVersionMS {
			t.Fatal("redelivery changed revision")
		}
	}
}

func TestAuthorizationPortDoesNotConflictWithManagedWeb(t *testing.T) {
	for _, address := range []string{managedweb.ACMEAddress, managedweb.HTTPAddress, native.ACMEAddress} {
		if cfg.DefaultAuthorizationAddress == address {
			t.Fatalf("authorization conflicts with web endpoint %s", address)
		}
	}
}
