package operations

import (
	"context"
	"testing"

	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
	store "laz/internal/server/storage"
)

func TestAuthRefreshFinalizesConnectionOnlyAfterAppliedAck(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/laz.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	user, err := st.CreateUser(model.User{Username: "ack", DisplayName: "Ack"})
	if err != nil {
		t.Fatal(err)
	}
	node, err := st.CreateNode(model.Node{Name: "ack-node", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	bundle, err := st.CreateConnectionBundle(model.ConnectionBundle{
		Connection:        model.Connection{UserID: user.ID, NodeID: node.ID, Name: "Phone", Protocol: model.ProtocolHysteria2},
		Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "secret", PasswordHash: "secret-hash"},
		Configs:           []model.IssuedConfig{{Kind: model.ConfigHy2URI, Name: "Phone", Config: "hy2://secret@example"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	connection := bundle.Connection
	if !connection.Pending() || connection.AppliedStatus != model.ConnectionStatusAbsent {
		t.Fatalf("connection must remain pending before ACK: %+v", connection)
	}

	called := false
	appliedCursor := connection.DesiredVersionMS - 1
	handler := AuthRefreshHandler{
		Store: st,
		Refresher: AuthRefresherFunc(func(_ context.Context, nodeID, userID util.UUID) (int64, error) {
			called = true
			if nodeID != node.ID || userID != user.ID {
				t.Fatalf("unexpected refresh request: node=%s user=%s", nodeID, userID)
			}
			return appliedCursor, nil
		}),
	}
	message := NewAuthRefreshMessage(AuthRefreshPayload{Initiator: testID("admin-id"), NodeID: node.ID, UserID: user.ID, SnapshotVersionMS: connection.DesiredVersionMS})
	pending, err := handler.Handle(context.Background(), message)
	if err != nil || pending.Status != transportstore.StatusPending || pending.RetryAt.IsZero() || pending.PublicReason != "" || len(pending.Events) != 0 {
		t.Fatalf("insufficient cursor should wait without error: %+v %v", pending, err)
	}
	stillPending, err := st.GetConnection(connection.ID)
	if err != nil || !stillPending.Pending() || !stillPending.LastErrorID.IsZero() {
		t.Fatalf("connection: %+v %v", stillPending, err)
	}
	appliedCursor = connection.DesiredVersionMS
	result, err := handler.Handle(context.Background(), NewAuthRefreshMessage(AuthRefreshPayload{Initiator: testID("admin-id"), NodeID: node.ID, UserID: user.ID, SnapshotVersionMS: connection.DesiredVersionMS}))
	if err != nil {
		t.Fatal(err)
	}
	if !called || result.Status != transportstore.StatusApplied || len(result.Events) != 2 {
		t.Fatalf("unexpected auth refresh result: called=%v result=%+v", called, result)
	}
	applied, err := st.GetConnection(connection.ID)
	if err != nil {
		t.Fatal(err)
	}
	if applied.Pending() || applied.AppliedStatus != model.ConnectionStatusActive || applied.AppliedVersionMS != applied.DesiredVersionMS {
		t.Fatalf("ACK was not finalized: %+v", applied)
	}
	for _, event := range result.Events {
		if event.EntityType != "connection" || event.EntityID != connection.ID || event.Type != "connection.applied" {
			t.Fatalf("unexpected event: %+v", event)
		}
	}
}

func TestAuthRefreshStoredCompletionDoesNotContactAgent(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/laz.db")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	u, err := st.CreateUser(model.User{Username: "maintenance", DisplayName: "Maintenance"})
	if err != nil {
		t.Fatal(err)
	}
	n, err := st.CreateNode(model.Node{Name: "maintenance", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateConnectionBundle(model.ConnectionBundle{Connection: model.Connection{UserID: u.ID, NodeID: n.ID, Name: "Phone", Protocol: model.ProtocolHysteria2}, Hysteria2Material: &model.Hysteria2ConnectionMaterial{Password: "test", PasswordHash: "test"}, Configs: []model.IssuedConfig{{Kind: model.ConfigHy2URI, Name: "Phone", Config: "hy2://test@example.com"}}})
	if err != nil {
		t.Fatal(err)
	}
	h := AuthRefreshHandler{Store: st, Refresher: AuthRefresherFunc(func(context.Context, util.UUID, util.UUID) (int64, error) { t.Fatal("contacted agent"); return 0, nil })}
	if err = h.CompleteWithoutDelivery(context.Background(), NewAuthRefreshMessage(AuthRefreshPayload{NodeID: n.ID, UserID: u.ID, SnapshotVersionMS: b.Connection.DesiredVersionMS})); err != nil {
		t.Fatal(err)
	}
	c, err := st.GetConnection(b.Connection.ID)
	if err != nil || c.Pending() || c.AppliedStatus != c.DesiredStatus {
		t.Fatal(c, err)
	}
}
