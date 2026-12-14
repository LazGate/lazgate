package client

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/enrollment"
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

func TestCreateConnectionsRetriesPartialGroup(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/laz.db")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = store.WrapSecrets(st, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"); err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.CreateUser(model.User{Username: "owner"})
	if err != nil {
		t.Fatal(err)
	}
	other, err := st.CreateUser(model.User{Username: "other"})
	if err != nil {
		t.Fatal(err)
	}
	first := createHysteriaNode(t, st, "first")
	second, err := st.CreateNode(model.Node{Name: "second", Type: model.NodeTypeNativeHy2})
	if err != nil {
		t.Fatal(err)
	}
	nodes := []util.UUID{first.ID, second.ID}
	tag, err := st.CreatePolicyTag(model.PolicyTag{Slug: "two", Name: "Two", AllowedNodeIDs: nodes, ConnectionLimit: 2})
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []util.UUID{user.ID, other.ID} {
		if _, err := st.AssignPolicyTag(model.UserPolicyTag{UserID: id, TagID: tag.ID}); err != nil {
			t.Fatal(err)
		}
	}
	svc := New(st, connections.New(st, enrollment.Adapters(st, func() (string, error) { return "synthetic", nil })))
	input := CreateConnectionInput{UserID: user.ID, ConnectionName: "Phone", NodeIDs: nodes}
	created, err := svc.CreateConnections(context.Background(), input)
	if err != nil || !created.Partial || len(created.Results) != 2 || created.Results[0].Status != "created" || created.Results[1].Status != "error" {
		t.Fatalf("unexpected first attempt %+v: %v", created, err)
	}
	groups, err := st.ConnectionGroups(user.ID)
	if err != nil || len(groups) != 1 || len(groups[0].ConnectionIDs) != 1 {
		t.Fatalf("group after partial creation %+v: %v", groups, err)
	}
	group := groups[0]
	token, err := st.ConnectionGroupToken(group.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.CreateConnections(context.Background(), CreateConnectionInput{UserID: other.ID, GroupID: group.ID, NodeIDs: nodes})
	if !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("foreign group must be forbidden: %v", err)
	}
	if _, err := st.CreateHysteria2NodeConfig(model.Hysteria2NodeConfig{NodeID: second.ID, EndpointHost: "second.example", EndpointPort: 443}); err != nil {
		t.Fatal(err)
	}
	input.GroupID, input.ConnectionName = group.ID, ""
	retried, err := svc.CreateConnections(context.Background(), input)
	if err != nil || retried.Partial || len(retried.Results) != 2 || retried.Results[0].Connection.ID != group.ConnectionIDs[0] || retried.Results[1].Status != "created" {
		t.Fatalf("unexpected retry %+v: %v", retried, err)
	}
	groups, err = st.ConnectionGroups(user.ID)
	if err != nil || len(groups) != 1 || groups[0].ID != group.ID || len(groups[0].ConnectionIDs) != 2 {
		t.Fatalf("group after retry %+v: %v", groups, err)
	}
	if again, err := st.ConnectionGroupToken(group.ID); err != nil || again != token {
		t.Fatal("subscription token changed", err)
	}
}

type retryEnrollmentQueue struct {
	queue.Store
	attempts           []util.UUID
	commitsBeforeError bool
}

var errEnrollmentQueue = errors.New("enrollment queue unavailable")

func (q *retryEnrollmentQueue) EnqueueIfAbsent(ctx context.Context, msg queue.Message) error {
	q.attempts = append(q.attempts, msg.ID)
	if len(q.attempts) == 1 && !q.commitsBeforeError {
		return errEnrollmentQueue
	}
	if err := q.Store.EnqueueIfAbsent(ctx, msg); err != nil {
		return err
	}
	if len(q.attempts) == 1 {
		return errEnrollmentQueue
	}
	return nil
}

func TestCreateConnectionsRetriesSavedEnrollment(t *testing.T) {
	for _, tc := range []struct {
		name               string
		commitsBeforeError bool
	}{{"enqueue failed", false}, {"enqueue acknowledgement lost", true}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			st, err := store.OpenSQLite(t.TempDir() + "/laz.db")
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			outbox, err := queue.OpenSQLite(t.TempDir() + "/queue.db")
			if err != nil {
				t.Fatal(err)
			}
			defer outbox.Close()
			transport := &retryEnrollmentQueue{Store: outbox, commitsBeforeError: tc.commitsBeforeError}
			user, err := st.CreateUser(model.User{Username: "test-retry"})
			if err != nil {
				t.Fatal(err)
			}
			node := createHysteriaNode(t, st, "node")
			nodes := []util.UUID{node.ID}
			tag, err := st.CreatePolicyTag(model.PolicyTag{Slug: "one", Name: "One", AllowedNodeIDs: nodes, ConnectionLimit: 1})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := st.AssignPolicyTag(model.UserPolicyTag{UserID: user.ID, TagID: tag.ID}); err != nil {
				t.Fatal(err)
			}
			manager := connections.New(st, enrollment.Adapters(st, func() (string, error) { return "synthetic", nil }))
			manager.SetTransport(transport)
			svc := New(st, manager)
			input := CreateConnectionInput{UserID: user.ID, ConnectionName: "Phone", NodeIDs: nodes}
			first, err := svc.CreateConnections(ctx, input)
			if err != nil || !first.Partial || len(first.Results) != 1 {
				t.Fatalf("expected partial enrollment: %+v %v", first, err)
			}
			saved := first.Results[0].Connection
			if saved.ID.IsZero() || !errors.Is(first.Results[0].Err, errEnrollmentQueue) || first.Results[0].Status != "error" {
				t.Fatalf("expected saved enrollment with queue error: %+v", first.Results[0])
			}
			groups, err := st.ConnectionGroups(user.ID)
			if err != nil || len(groups) != 1 {
				t.Fatalf("saved group: %+v %v", groups, err)
			}
			input.GroupID = groups[0].ID
			retry, err := svc.CreateConnections(ctx, input)
			if err != nil || retry.Partial || len(retry.Results) != 1 || retry.Results[0].Connection.ID != saved.ID {
				t.Fatalf("expected retry of saved enrollment at quota: %+v %v", retry, err)
			}
			if len(transport.attempts) != 2 || transport.attempts[0] != transport.attempts[1] {
				t.Fatalf("expected a second enqueue with the same ID: %v", transport.attempts)
			}
			messages, err := outbox.LeasePending(ctx, queue.ServerActorID, 10, time.Minute, queue.ExpirationPolicy{DefaultLifetime: time.Hour})
			if err != nil || len(messages) != 1 {
				t.Fatalf("expected exactly one queued refresh: %+v %v", messages, err)
			}
			groups, err = st.ConnectionGroups(user.ID)
			if err != nil || len(groups) != 1 || len(groups[0].ConnectionIDs) != 1 || groups[0].ConnectionIDs[0] != saved.ID {
				t.Fatalf("retry changed membership: %+v %v", groups, err)
			}
		})
	}
}

func TestConcurrentSelfServiceRespectsConnectionLimit(t *testing.T) {
	st, err := store.OpenSQLite(t.TempDir() + "/laz.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	user, err := st.CreateUser(model.User{Username: "limited-user"})
	if err != nil {
		t.Fatal(err)
	}
	node := createHysteriaNode(t, st, "node")
	nodes := []util.UUID{node.ID}
	tag, err := st.CreatePolicyTag(model.PolicyTag{Slug: "one", Name: "One", AllowedNodeIDs: nodes, ConnectionLimit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.AssignPolicyTag(model.UserPolicyTag{UserID: user.ID, TagID: tag.ID}); err != nil {
		t.Fatal(err)
	}
	manager := connections.New(st, enrollment.Adapters(st, func() (string, error) { return "synthetic", nil }))
	paused := &pausingEnrollment{ConnectionManager: manager, preparing: make(chan struct{}), resume: make(chan struct{})}
	resume := sync.OnceFunc(func() { close(paused.resume) })
	service := New(st, paused)
	create := func(ctx context.Context, name string) error {
		result, err := service.CreateConnections(ctx, CreateConnectionInput{UserID: user.ID, ConnectionName: name, NodeIDs: nodes})
		if err == nil && result.Partial {
			return result.Results[0].Err
		}
		return err
	}

	var firstErr error
	firstDone := make(chan struct{})
	go func() {
		defer close(firstDone)
		firstErr = create(t.Context(), "Phone")
	}()
	defer func() {
		resume()
		<-firstDone
	}()
	select {
	case <-paused.preparing:
	case <-firstDone:
		t.Fatalf("first enrollment never reached preparation: %v", firstErr)
	}

	// The first enrollment holds a slot while it prepares credentials. A
	// concurrent request can cancel while waiting for the same user's quota.
	wait, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if err := create(wait, "Tablet"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("concurrent request proceeded before the quota was settled: %v", err)
	}

	resume()
	<-firstDone
	if firstErr != nil {
		t.Fatal(firstErr)
	}
	if err := create(t.Context(), "Tablet"); !errors.Is(err, access.ErrConnectionLimitReached) {
		t.Fatalf("expected the saved connection to consume quota: %v", err)
	}
}

type pausingEnrollment struct {
	ConnectionManager
	preparing chan struct{}
	resume    chan struct{}
}

func (p *pausingEnrollment) CreateEnrollmentConnection(ctx context.Context, node model.Node, user model.User, name string, groupID util.UUID) (connections.ConnectionResult, error) {
	if name == "Phone" {
		close(p.preparing)
		<-p.resume
	}
	return p.ConnectionManager.CreateEnrollmentConnection(ctx, node, user, name, groupID)
}
