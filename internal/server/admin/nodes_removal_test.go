package admin_test

import (
	"laz/internal/server/admin"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
	"testing"
)

func TestRemovedNodeHiddenFromOverview(t *testing.T) {
	s, err := store.OpenSQLite(t.TempDir() + "/nodes.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	a, err := s.CreateNode(model.Node{Name: "removed", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.CreateNode(model.Node{Name: "kept", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.SoftDeleteNode(a.ID); err != nil {
		t.Fatal(err)
	}
	items, err := admin.ReadNodes(t.Context(), s, nil)
	if err != nil || len(items) != 1 || items[0].Node.ID != b.ID {
		t.Fatalf("overview=%v err=%v", items, err)
	}
	if n, err := s.GetNode(a.ID); err != nil || n.Status != model.StatusDeleted {
		t.Fatal(n, err)
	}
}
