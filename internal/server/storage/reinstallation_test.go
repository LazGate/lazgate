package store

import (
	"laz/internal/common/util"
	agent "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
	"testing"
)

func TestReplacementPreservesNodeAndFencesOldAgent(t *testing.T) {
	st, err := OpenSQLite(t.TempDir() + "/main.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	node, instance, old, err := st.CreateNodeWithInstanceAndAgentInstallation(model.Node{Name: "reinstall", Type: model.NodeTypeNativeHy2}, model.NodeInstance{Host: "192.0.2.1", SSHUser: "management", SSHKey: "retained-key"}, model.AgentInstallation{AgentType: "hysteria2", CertificateFingerprintSHA256: testHash("old")})
	if err != nil {
		t.Fatal(err)
	}
	record, err := st.LookupActiveAgentInstallation(old.CertificateFingerprintSHA256)
	if err != nil {
		t.Fatal(err)
	}
	stream := agent.NewStreamNode[int, int](node.ID, old.ID, nil, 1, 1)
	defer stream.Close()
	if err = record.Streams.Register(stream); err != nil {
		t.Fatal(err)
	}
	next := model.AgentInstallation{ID: util.New(), NodeInstanceID: instance.ID, AgentType: old.AgentType, CertificateFingerprintSHA256: testHash("replacement")}
	if err = st.ReplaceAgentInstallation(old.ID, next); err != nil {
		t.Fatal(err)
	}
	if stream.Open() {
		t.Fatal("old stream still active")
	}
	if _, err = st.LookupActiveAgentInstallation(old.CertificateFingerprintSHA256); err == nil {
		t.Fatal("old certificate accepted")
	}
	replacement, err := st.LookupActiveAgentInstallation(next.CertificateFingerprintSHA256)
	if err != nil || replacement.NodeID != node.ID {
		t.Fatal(replacement, err)
	}
	host, err := st.GetActiveNodeInstance(node.ID)
	if err != nil || host.ID != instance.ID || host.SSHKey != "retained-key" {
		t.Fatal(host, err)
	}
}
