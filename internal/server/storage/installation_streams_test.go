package store

import (
	"database/sql"
	"laz/internal/common/util"
	agent "laz/internal/server/agent/common"
	"laz/internal/server/common/model"
	"os"
	"testing"
)

func TestInstallationStreamsDisable(t *testing.T) {
	st, err := OpenSQLite(t.TempDir() + "/main.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	testInstallationStreamsDisable(t, st)
}
func testInstallationStreamsDisable(t *testing.T, st *SQLStore) {
	create := func() (model.Node, model.NodeInstance, model.AgentInstallation) {
		node, instance, installation, err := st.CreateNodeWithInstanceAndAgentInstallation(model.Node{Name: util.New().String(), Type: model.NodeTypeNativeHy2}, model.NodeInstance{Host: "192.0.2.1"}, model.AgentInstallation{AgentType: "hysteria2", CertificateFingerprintSHA256: testHash(util.New().String())})
		if err != nil {
			t.Fatal(err)
		}
		return node, instance, installation
	}
	node, instance, first := create()
	second, err := st.CreateAgentInstallation(model.AgentInstallation{NodeInstanceID: instance.ID, AgentType: "amneziawg", CertificateFingerprintSHA256: testHash(util.New().String())})
	if err != nil {
		t.Fatal(err)
	}
	other, _, keep := create()
	attach := func(installation model.AgentInstallation) *agent.StreamNode[int, int] {
		record, err := st.LookupActiveAgentInstallation(installation.CertificateFingerprintSHA256)
		if err != nil {
			t.Fatal(err)
		}
		stream := agent.NewStreamNode[int, int](record.NodeID, record.ID, nil, 1, 1)
		if err := record.Streams.Register(stream); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { stream.Close(); record.Streams.Unregister(stream) })
		return stream
	}
	a, b, c := attach(first), attach(first), attach(second)
	kept := attach(keep)
	record, err := st.LookupActiveAgentInstallation(first.CertificateFingerprintSHA256)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.DisableAgentInstallation(first.ID); err != nil {
		t.Fatal(err)
	}
	if a.Open() || b.Open() || !c.Open() || !kept.Open() {
		t.Fatal("disable affected wrong streams")
	}
	select {
	case <-a.Done():
	default:
		t.Fatal("idle stream not physically closed")
	}
	if err := record.Streams.Register(agent.NewStreamNode[int, int](node.ID, first.ID, nil, 1, 1)); err == nil {
		t.Fatal("late registration accepted")
	}
	if _, err := st.LookupActiveAgentInstallation(first.CertificateFingerprintSHA256); err == nil {
		t.Fatal("disabled installation authenticated")
	}
	saved, err := st.GetNode(node.ID)
	if err != nil || saved.Status != model.StatusActive {
		t.Fatal("installation disable changed node status", err)
	}
	if _, err := st.SoftDeleteNode(node.ID); err != nil {
		t.Fatal(err)
	}
	if c.Open() || !kept.Open() {
		t.Fatal("node removal did not disable its remaining installations")
	}
	if _, err := st.LookupActiveAgentInstallation(second.CertificateFingerprintSHA256); err == nil {
		t.Fatal("node removal left installation active")
	}
	saved, err = st.GetNode(other.ID)
	if err != nil || saved.Status != model.StatusActive {
		t.Fatal("other node affected", err)
	}
}

func TestInstallationStreamsRestoreAtStartup(t *testing.T) {
	path := t.TempDir() + "/main.db"
	st, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	_, _, installation, err := st.CreateNodeWithInstanceAndAgentInstallation(model.Node{Name: "restore", Type: model.NodeTypeNativeHy2}, model.NodeInstance{Host: "192.0.2.1"}, model.AgentInstallation{AgentType: "hysteria2", CertificateFingerprintSHA256: testHash("restore-installation")})
	if err != nil {
		t.Fatal(err)
	}
	old, err := st.LookupActiveAgentInstallation(installation.CertificateFingerprintSHA256)
	if err != nil {
		t.Fatal(err)
	}
	st.Close()
	st, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	current, err := st.LookupActiveAgentInstallation(installation.CertificateFingerprintSHA256)
	if err != nil || current.Streams == nil || current.Streams == old.Streams {
		t.Fatal("startup did not restore installation", err)
	}
	stream := agent.NewStreamNode[int, int](current.NodeID, current.ID, nil, 1, 1)
	if err := current.Streams.Register(stream); err != nil {
		t.Fatal(err)
	}
	if err := old.Streams.Register(stream); err == nil {
		t.Fatal("stale registry accepted stream")
	}
	if err := st.DisableAgentInstallation(installation.ID); err != nil {
		t.Fatal(err)
	}
}
func TestPostgresInstallationStreamsDisable(t *testing.T) {
	base := os.Getenv("LAZ_TEST_POSTGRES_URL")
	if base == "" {
		t.Skip("LAZ_TEST_POSTGRES_URL required")
	}
	db, err := sql.Open("pgx", base)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	schema := util.New().String()
	if _, err := db.Exec("create schema " + quotePostgresIdentifier(schema)); err != nil {
		t.Fatal(err)
	}
	defer db.Exec("drop schema " + quotePostgresIdentifier(schema) + " cascade")
	st, err := OpenPostgres(postgresURLWithSchema(t, base, schema))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	testInstallationStreamsDisable(t, st)
}
