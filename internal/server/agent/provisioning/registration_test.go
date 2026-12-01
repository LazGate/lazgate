package provisioning_test

import (
	"errors"
	"testing"

	"laz/internal/common/digest"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

type lostRegistrationACK struct{ provisioning.RegistrationStore }

func (s lostRegistrationACK) CreateNodeWithInstanceAndAgentInstallation(n model.Node, h model.NodeInstance, a model.AgentInstallation) (model.Node, model.NodeInstance, model.AgentInstallation, error) {
	_, _, _, err := s.RegistrationStore.CreateNodeWithInstanceAndAgentInstallation(n, h, a)
	if err == nil {
		err = errors.New("simulated lost commit acknowledgement")
	}
	return model.Node{}, model.NodeInstance{}, model.AgentInstallation{}, err
}

func TestRegistrationRecoversCommittedIdentityAcrossRestart(t *testing.T) {
	for _, protocol := range []struct {
		kind  model.NodeType
		agent string
	}{{model.NodeTypeNativeHy2, "hysteria2"}, {model.NodeTypeNativeMasque, "masque"}, {model.NodeTypeNativeAmneziaWG, "amneziawg"}} {
		t.Run(protocol.agent, func(t *testing.T) {
			path := t.TempDir() + "/main.db"
			open := func() *store.SecureStore {
				raw, err := store.OpenSQLite(path)
				if err != nil {
					t.Fatal(err)
				}
				st, err := store.WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
				if err != nil {
					t.Fatal(err)
				}
				return st
			}
			st := open()
			n := model.Node{ID: util.New(), Name: "VPN", Type: protocol.kind}
			h := model.NodeInstance{ID: util.New(), NodeID: n.ID, Host: "192.0.2.1", SSHUser: "management", SSHKey: "test-secret"}
			a := model.AgentInstallation{ID: util.New(), NodeInstanceID: h.ID, AgentType: protocol.agent, CertificateFingerprintSHA256: digest.Sum256([]byte("test-cert"))}
			first, host, agent, err := provisioning.EnsureRegistration(lostRegistrationACK{st}, n, h, a)
			if err != nil {
				t.Fatal(err)
			}
			if err = st.Close(); err != nil {
				t.Fatal(err)
			}
			st = open()
			defer st.Close()
			second, host2, agent2, err := provisioning.EnsureRegistration(st, n, h, a)
			if err != nil || first.ID != second.ID || !first.CreatedAt.Equal(second.CreatedAt) || host.SSHKey != host2.SSHKey || agent.ID != agent2.ID {
				t.Fatalf("identity not preserved: %v", err)
			}
			h.SSHKey = "changed-secret"
			if _, _, _, err = provisioning.EnsureRegistration(st, n, h, a); err == nil {
				t.Fatal("accepted different management key")
			}
			h.SSHKey = "test-secret"
			a.CertificateFingerprintSHA256 = digest.Sum256([]byte("other-cert"))
			if _, _, _, err = provisioning.EnsureRegistration(st, n, h, a); err == nil {
				t.Fatal("accepted different certificate")
			}
			saved, err := st.GetNodeInstance(h.ID)
			if err != nil || saved.SSHKey != "test-secret" {
				t.Fatal("overwrote identity")
			}
		})
	}
}
