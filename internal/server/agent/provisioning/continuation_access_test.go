package provisioning

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	"testing"
)

type continuationAccessStore struct {
	node     model.Node
	instance model.NodeInstance
	agent    model.AgentInstallation
	missing  bool
}

func (s continuationAccessStore) GetNode(util.UUID) (model.Node, error) {
	if s.missing {
		return model.Node{}, storageerrors.ErrNotFound
	}
	return s.node, nil
}
func (s continuationAccessStore) GetActiveNodeInstance(util.UUID) (model.NodeInstance, error) {
	return s.instance, nil
}
func (s continuationAccessStore) GetActiveAgentInstallation(id util.UUID) (model.AgentInstallation, error) {
	if id != s.instance.ID {
		return model.AgentInstallation{}, storageerrors.ErrNotFound
	}
	return s.agent, nil
}
func TestContinuationRefreshesAccessButRejectsReplacement(t *testing.T) {
	node, instance, agent := util.New(), util.New(), util.New()
	st := continuationAccessStore{node: model.Node{ID: node}, instance: model.NodeInstance{ID: instance, NodeID: node, Host: "192.0.2.2", SSHPort: 2222, SSHUser: "management", SSHKey: "new-key"}, agent: model.AgentInstallation{ID: agent, NodeInstanceID: instance}}
	saved := SSHConfig{Host: "192.0.2.1", Port: 22, User: "root", Password: "old-password", PrivateKey: "old-key"}
	got, err := CurrentInstallationAccess(st, node, instance, agent, saved)
	if err != nil || got.Host != "192.0.2.2" || got.PrivateKey != "new-key" || got.Password != "" {
		t.Fatal(got.Host, err)
	}
	st.agent.ID = util.New()
	if _, err = CurrentInstallationAccess(st, node, instance, agent, saved); err == nil {
		t.Fatal("replaced installation accepted")
	}
	st.missing = true
	got, err = CurrentInstallationAccess(st, node, instance, agent, saved)
	if err != nil || got.Password != saved.Password || got.Host != saved.Host {
		t.Fatal("bootstrap access lost", err)
	}
}
