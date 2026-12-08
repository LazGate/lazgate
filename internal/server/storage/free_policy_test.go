package store

import (
	"path/filepath"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/access"
	"laz/internal/server/common/model"
)

func TestFreePolicyIncludesFutureNodes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "free.db")
	st, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { st.Close() }()
	tags := st.ListPolicyTags()
	if len(tags) != 1 || tags[0].Name != "Free" || !tags[0].AllNodes || tags[0].ConnectionLimit != -1 {
		t.Fatalf("default policies: %+v", tags)
	}
	free := tags[0]
	u, err := st.CreateUserWithPolicies(model.User{Username: "free-user"}, []util.UUID{free.ID})
	if err != nil {
		t.Fatal(err)
	}
	service := access.New(st)
	for _, name := range []string{"first", "future"} {
		node, err := st.CreateNode(model.Node{Name: name, Type: model.NodeTypeNativeHy2})
		if err != nil {
			t.Fatal(err)
		}
		nodes, err := service.AllowedNodes(service.EffectivePolicy(u.ID), []util.UUID{node.ID})
		if err != nil || len(nodes) != 1 || nodes[0].ID != node.ID {
			t.Fatalf("%s: nodes=%v err=%v", name, nodes, err)
		}
	}
	if err := service.CheckConnectionLimit(u.ID, service.EffectivePolicy(u.ID).ConnectionLimit, 100000); err != nil {
		t.Fatal(err)
	}
	if err := st.SetUserPolicies(u.ID, nil); err != nil {
		t.Fatal(err)
	}
	if service.EffectivePolicy(u.ID).ConnectionLimit != 0 {
		t.Fatal("Free implicitly assigned")
	}
	free.Name = "Renamed"
	if _, err := st.SaveAccessPolicy(free, nil); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	tags = st.ListPolicyTags()
	if len(tags) != 1 || tags[0].Name != "Renamed" || !tags[0].AllNodes || len(tags[0].AllowedNodeIDs) != 2 {
		t.Fatalf("reopen: %+v", tags)
	}
	if err := st.DeleteAccessPolicy(free.ID); err != nil {
		t.Fatal(err)
	}
	if err := st.migrate(); err != nil {
		t.Fatal(err)
	}
	if st.ListPolicyTags()[0].Status != model.StatusDeleted {
		t.Fatal("deleted Free restored")
	}
}
