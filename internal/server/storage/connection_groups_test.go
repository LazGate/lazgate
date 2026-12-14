package store

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	"strings"
	"testing"
)

func TestConnectionGroups(t *testing.T) {
	raw := openTargetSQLite(t)
	st, err := WrapSecrets(raw, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	user := mustCreateUser(t, st, "groups")
	other := mustCreateUser(t, st, "other")
	node := mustCreateNode(t, st, model.NodeTypeNativeHy2, "Main")
	var group util.UUID
	create := func(owner util.UUID, name string, g util.UUID) (model.ConnectionBundle, error) {
		return st.CreateConnectionBundle(model.ConnectionBundle{GroupID: g, Connection: model.Connection{UserID: owner, NodeID: node.ID, Name: name, Protocol: model.ProtocolHysteria2}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "secret", PasswordHash: "hash"}})
	}
	first, err := create(user.ID, "Phone", group)
	if err != nil {
		t.Fatal(err)
	}
	group = first.GroupID
	if _, err = create(user.ID, "Laptop", group); err != nil {
		t.Fatal(err)
	}
	if _, err = create(other.ID, "Foreign", group); err == nil {
		t.Fatal("foreign membership accepted")
	}
	list, err := st.ConnectionGroups(user.ID)
	if err != nil || len(list) != 1 || len(list[0].ConnectionIDs) != 2 {
		t.Fatal("group not persisted", list, err)
	}
	if foreign, err := st.ConnectionGroups(other.ID); err != nil || len(foreign) != 0 {
		t.Fatal("failed insert leaked group")
	}
	token, err := st.ConnectionGroupToken(group)
	if err != nil {
		t.Fatal(err)
	}
	again, err := st.ConnectionGroupToken(group)
	if err != nil || token != again {
		t.Fatal("unstable token", err)
	}
	found, err := st.GroupByTokenHash(token.Hash())
	if err != nil || found.ID != group || found.UserID != user.ID {
		t.Fatal("bad token lookup", err)
	}
	var encrypted string
	if err = raw.queryRow(`select token_encrypted from connection_group_tokens where group_id=?`, group).Scan(&encrypted); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(encrypted, token.String()) || !strings.HasPrefix(encrypted, "enc:") {
		t.Fatal("plaintext group token")
	}
	if _, err = st.UpdateConnectionDesiredStatus(first.Connection.ID, model.ConnectionStatusDeleted); err != nil {
		t.Fatal(err)
	}
	list, err = st.ConnectionGroups(user.ID)
	if err != nil || len(list) != 1 || len(list[0].ConnectionIDs) != 1 {
		t.Fatal("deleted member remains", list, err)
	}
}

func TestConcurrentConnectionGroupCreationByName(t *testing.T) {
	st := openTargetSQLite(t)
	if _, err := WrapSecrets(st, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"); err != nil {
		t.Fatal(err)
	}
	testConcurrentConnectionGroupCreationByName(t, st)
}

func testConcurrentConnectionGroupCreationByName(t *testing.T, st *SQLStore) {
	t.Helper()
	var before, after int64
	if err := st.queryRow("select issued from subscription_code_counter").Scan(&before); err != nil {
		t.Fatal(err)
	}
	user := mustCreateUser(t, st, "concurrent-groups")
	nodes := []model.Node{
		mustCreateNode(t, st, model.NodeTypeNativeHy2, "First"),
		mustCreateNode(t, st, model.NodeTypeNativeHy2, "Second"),
	}
	start := make(chan struct{})
	results := make(chan error, len(nodes))
	for _, n := range nodes {
		go func() {
			<-start
			_, err := st.CreateConnectionBundle(model.ConnectionBundle{
				Connection:        model.Connection{UserID: user.ID, NodeID: n.ID, Name: " Phone ", Protocol: model.ProtocolHysteria2},
				Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "synthetic", PasswordHash: "hash"},
			})
			results <- err
		}()
	}
	close(start)
	for range nodes {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	groups, err := st.ConnectionGroups(user.ID)
	if err != nil || len(groups) != 1 || groups[0].Name != "Phone" || len(groups[0].ConnectionIDs) != len(nodes) {
		t.Fatalf("expected one group containing both nodes, got %+v: %v", groups, err)
	}
	if err := st.queryRow("select issued from subscription_code_counter").Scan(&after); err != nil || after-before != 3 {
		t.Fatal("expected one group code and two connection codes", after-before, err)
	}
	key, err := st.ConnectionGroupToken(groups[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	code, err := st.SubscriptionCode(key)
	if err != nil || code == "" {
		t.Fatal("group code unavailable", err)
	}
}
