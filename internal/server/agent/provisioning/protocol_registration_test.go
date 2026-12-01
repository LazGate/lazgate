package provisioning_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/hysteria"
	"laz/internal/server/agent/masque"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	"laz/internal/server/common/pki"
	store "laz/internal/server/storage"
)

type interruptedConfigStore struct {
	*store.SecureStore
	fail bool
}

func (s *interruptedConfigStore) CreateHysteria2NodeConfig(c model.Hysteria2NodeConfig) (model.Hysteria2NodeConfig, error) {
	if s.fail {
		s.fail = false
		return c, errors.New("simulated interruption before configuration write")
	}
	return s.SecureStore.CreateHysteria2NodeConfig(c)
}
func (s *interruptedConfigStore) CreateMasqueNodeConfig(c model.MasqueNodeConfig) (model.MasqueNodeConfig, error) {
	if s.fail {
		s.fail = false
		return c, errors.New("simulated interruption before configuration write")
	}
	return s.SecureStore.CreateMasqueNodeConfig(c)
}
func configRecoveryStore(t *testing.T) *interruptedConfigStore {
	t.Helper()
	raw, err := store.OpenSQLite(t.TempDir() + "/main.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { raw.Close() })
	st, err := store.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	return &interruptedConfigStore{st, true}
}

func TestHysteriaRegistrationResumesAfterIdentityAndPreservesRevision(t *testing.T) {
	st := configRecoveryStore(t)
	installer := hysteria.NewInstaller(st)
	state := hysteria.InstallState{NodeID: util.New(), NodeInstanceID: util.New(), InstallationID: util.New(), AgentType: "hysteria2", PrivateKey: "test-key", PublicDomain: "vpn.example", Input: hysteria.InstallInput{NodeName: "VPN", SSHHost: "192.0.2.1", SSHPort: 22, ObfsEnabled: true}}
	mtls, err := provisioning.GenerateMTLSFiles(state.InstallationID)
	if err != nil {
		t.Fatal(err)
	}
	state.NodeCertPEM = mtls.NodeCertPEM
	if _, err = installer.ExecuteHysteriaStep(context.Background(), hysteria.StepTypeRegisterNode, state); err == nil {
		t.Fatal("missing injected failure")
	}
	if _, err = installer.ExecuteHysteriaStep(context.Background(), hysteria.StepTypeRegisterNode, state); err != nil {
		t.Fatal(err)
	}
	before, err := st.GetHysteria2NodeConfig(state.NodeID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = installer.ExecuteHysteriaStep(context.Background(), hysteria.StepTypeRegisterNode, state); err != nil {
		t.Fatal(err)
	}
	after, err := st.GetHysteria2NodeConfig(state.NodeID)
	if err != nil || before.ConfigVersionMS != after.ConfigVersionMS {
		t.Fatal("changed revision on redelivery")
	}
	state.ObfsPassword = "different"
	if _, err = installer.ExecuteHysteriaStep(context.Background(), hysteria.StepTypeRegisterNode, state); err == nil {
		t.Fatal("accepted conflicting config")
	}
}

func TestMasqueRegistrationResumesAfterIdentityAndPreservesCA(t *testing.T) {
	st := configRecoveryStore(t)
	installer := masque.NewInstaller(st)
	nodeID, installationID := util.New(), util.New()
	mtls, err := provisioning.GenerateMTLSFiles(installationID)
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]any{"operation_id": util.New(), "node_id": nodeID, "instance_id": util.New(), "installation_id": installationID, "ssh_key": "test-key", "mtls": mtls, "client_ca": pki.Identity{CertificatePEM: "test-ca", PrivateKeyPEM: "test-ca-key"}, "input": masque.InstallRequest{NodeName: "VPN", SSHHost: "192.0.2.1", SSHPort: 22, PublicDomain: "vpn.example"}}
	run := func() queue.Status {
		raw, err := json.Marshal(state)
		if err != nil {
			t.Fatal(err)
		}
		r, err := installer.Handle(context.Background(), queue.Message{Type: "masque.install.register", Payload: raw})
		if err != nil {
			t.Fatal(err)
		}
		return r.Status
	}
	if run() != queue.StatusFailed {
		t.Fatal("missing injected failure")
	}
	if run() != queue.StatusApplied {
		t.Fatal("failed to resume registration")
	}
	before, err := st.GetMasqueNodeConfig(nodeID)
	if err != nil {
		t.Fatal(err)
	}
	if run() != queue.StatusApplied {
		t.Fatal("redelivery failed")
	}
	after, err := st.GetMasqueNodeConfig(nodeID)
	if err != nil || before.ConfigVersionMS != after.ConfigVersionMS || after.ClientCAKeyPEM != "test-ca-key" {
		t.Fatal("changed CA or revision")
	}
	state["client_ca"] = pki.Identity{CertificatePEM: "other", PrivateKeyPEM: "other"}
	if run() != queue.StatusFailed {
		t.Fatal("accepted conflicting CA")
	}
}
