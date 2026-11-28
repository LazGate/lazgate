package client

import (
	"context"
	"errors"
	"laz/internal/server/agent/enrollment"
	"testing"

	"laz/internal/common/util"
	"laz/internal/server/common/access"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestConnectionPolicyLimitsSelfServiceAndAllowedNodes(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/laz.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	user, err := st.CreateUser(model.User{Username: "self-service", DisplayName: "Self Service"})
	if err != nil {
		t.Fatal(err)
	}
	nodeA := createHysteriaNode(t, st, "node-a")
	nodeB := createHysteriaNode(t, st, "node-b")
	deniedNode := createHysteriaNode(t, st, "node-denied")
	tag, err := st.CreatePolicyTag(model.PolicyTag{Slug: "two", Name: "Two connections", AllowedNodeIDs: []util.UUID{nodeA.ID, nodeB.ID}, ConnectionLimit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.AssignPolicyTag(model.UserPolicyTag{UserID: user.ID, TagID: tag.ID}); err != nil {
		t.Fatal(err)
	}

	manager := connections.New(st, enrollment.Adapters(st, func() (string, error) { return "generated-password", nil }))
	service := New(st, manager)
	if err := service.ValidateNewConnections(user.ID, []util.UUID{nodeA.ID, nodeB.ID}); err != nil {
		t.Fatal(err)
	}
	if err := service.ValidateNewConnections(user.ID, []util.UUID{deniedNode.ID}); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("unexpected validation: %v", err)
	}
	created, err := service.CreateConnections(context.Background(), CreateConnectionInput{UserID: user.ID, ConnectionName: "Phone", NodeIDs: []util.UUID{nodeA.ID, nodeB.ID}})
	if err != nil {
		t.Fatal(err)
	}
	if created.Partial || len(created.Results) != 2 {
		t.Fatalf("unexpected create result: %+v", created)
	}
	groups, err := st.ConnectionGroups(user.ID)
	if err != nil || len(groups) != 1 || groups[0].Name != "Phone" || len(groups[0].ConnectionIDs) != 2 {
		t.Fatalf("creation did not preserve its group: %+v %v", groups, err)
	}
	count, err := st.CountActiveConnectionsForUser(user.ID)
	if err != nil || count != 2 {
		t.Fatalf("active connection count=%d err=%v", count, err)
	}
	if err := service.ValidateNewConnections(user.ID, []util.UUID{nodeA.ID}); !errors.Is(err, access.ErrConnectionLimitReached) {
		t.Fatalf("admin validation must enforce remaining quota: %v", err)
	}

	_, err = service.CreateConnections(context.Background(), CreateConnectionInput{UserID: user.ID, ConnectionName: "Tablet", NodeIDs: []util.UUID{nodeA.ID}})
	if !errors.Is(err, access.ErrConnectionLimitReached) {
		t.Fatalf("expected connection limit error, got %v", err)
	}
	_, err = service.CreateConnections(context.Background(), CreateConnectionInput{UserID: user.ID, ConnectionName: "Denied", NodeIDs: []util.UUID{deniedNode.ID}})
	if !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("expected forbidden node error, got %v", err)
	}
}

func createHysteriaNode(t *testing.T, st *store.SQLStore, name string) model.Node {
	t.Helper()
	node, err := st.CreateNode(model.Node{Name: name, Type: model.NodeTypeNativeHy2, Region: "NL-Amsterdam"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: node.ID, EndpointHost: name + ".example", EndpointPort: 443}); err != nil {
		t.Fatal(err)
	}
	return node
}
