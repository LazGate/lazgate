package client

import (
	"context"
	"strings"
	"sync"

	"laz/internal/common/util"
	"laz/internal/server/common/access"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
)

type Service struct {
	*access.Service
	store      Store
	manager    ConnectionManager
	creationMu sync.Mutex
	creating   map[util.UUID]chan struct{}
}

type Store interface {
	GetUser(id util.UUID) (model.User, error)
	GetConnection(id util.UUID) (model.Connection, error)
	ListConnections() []model.Connection
	ConnectionGroups(util.UUID) ([]model.ConnectionGroup, error)
	ListPolicyTags() []model.PolicyTag
	ListUserPolicyTags(userID util.UUID) []model.UserPolicyTag
	CountActiveConnectionsForUser(userID util.UUID) (int, error)
	ListNodes() []model.Node
}

type ConnectionManager interface {
	EnsureEnrollmentRefresh(context.Context, model.Connection) error
	CreateEnrollmentConnection(ctx context.Context, node model.Node, user model.User, name string, groupID util.UUID) (connections.ConnectionResult, error)
	DeleteConnection(ctx context.Context, connection model.Connection, node model.Node) (model.Connection, error)
}

func New(st Store, manager ConnectionManager) *Service {
	return &Service{Service: access.New(st), store: st, manager: manager}
}

type CreateConnectionInput struct {
	UserID         util.UUID
	GroupID        util.UUID
	ConnectionName string
	NodeIDs        []util.UUID
}

type CreateConnectionResult struct {
	Results []ConnectionResult
	Partial bool
}

type ConnectionResult struct {
	Node       model.Node
	Connection model.Connection
	Status     string
	Err        error
}

// beginCreation serializes self-service enrollment for each user in the server
// process. The quota and existing group membership are read after acquiring it.
func (s *Service) beginCreation(ctx context.Context, userID util.UUID) (func(), error) {
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		s.creationMu.Lock()
		done := s.creating[userID]
		if done == nil {
			done = make(chan struct{})
			if s.creating == nil {
				s.creating = make(map[util.UUID]chan struct{})
			}
			s.creating[userID] = done
			s.creationMu.Unlock()
			return func() {
				s.creationMu.Lock()
				delete(s.creating, userID)
				close(done)
				s.creationMu.Unlock()
			}, nil
		}
		s.creationMu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-done:
		}
	}
}

func (s *Service) CreateConnections(ctx context.Context, input CreateConnectionInput) (CreateConnectionResult, error) {
	release, err := s.beginCreation(ctx, input.UserID)
	if err != nil {
		return CreateConnectionResult{}, err
	}
	defer release()

	user, err := s.store.GetUser(input.UserID)
	if err != nil {
		return CreateConnectionResult{}, err
	}
	if user.Status != model.UserStatusActive {
		return CreateConnectionResult{}, access.ErrForbidden
	}
	name := strings.TrimSpace(input.ConnectionName)
	groups, err := s.store.ConnectionGroups(user.ID)
	if err != nil {
		return CreateConnectionResult{}, err
	}
	var group model.ConnectionGroup
	for _, candidate := range groups {
		if (!input.GroupID.IsZero() && candidate.ID == input.GroupID) || (input.GroupID.IsZero() && candidate.Name == name) {
			group = candidate
			name = group.Name
			break
		}
	}
	if !input.GroupID.IsZero() && group.ID.IsZero() {
		return CreateConnectionResult{}, access.ErrForbidden
	}
	if err := model.ValidateName("connection_name", name); err != nil {
		return CreateConnectionResult{}, err
	}
	policy := s.EffectivePolicy(user.ID)
	if policy.ConnectionLimit == 0 {
		return CreateConnectionResult{}, access.ErrForbidden
	}
	nodes, err := s.AllowedNodes(policy, input.NodeIDs)
	if err != nil {
		return CreateConnectionResult{}, err
	}
	requested := make(map[util.UUID]bool, len(nodes))
	for _, node := range nodes {
		requested[node.ID] = true
	}
	existing := make(map[util.UUID]model.Connection)
	for _, id := range group.ConnectionIDs {
		connection, err := s.store.GetConnection(id)
		if err != nil {
			return CreateConnectionResult{}, err
		}
		if requested[connection.NodeID] && connection.DesiredStatus != model.ConnectionStatusDeleted {
			existing[connection.NodeID] = connection
		}
	}
	if len(existing) < len(nodes) {
		if err = s.CheckConnectionLimit(user.ID, policy.ConnectionLimit, len(nodes)-len(existing)); err != nil {
			return CreateConnectionResult{}, err
		}
	}
	result := CreateConnectionResult{Results: make([]ConnectionResult, 0, len(nodes))}
	for _, node := range nodes {
		item := ConnectionResult{Node: node}
		if connection, ok := existing[node.ID]; ok {
			item.Status, item.Connection = "existing", connection
			item.Err = s.manager.EnsureEnrollmentRefresh(ctx, connection)
		} else {
			created, err := s.manager.CreateEnrollmentConnection(ctx, node, user, name, group.ID)
			item.Status, item.Connection, item.Err = "created", created.Connection, err
		}
		if item.Err != nil {
			item.Status, result.Partial = "error", true
		}
		result.Results = append(result.Results, item)
	}
	return result, nil
}

func (s *Service) DeleteConnection(ctx context.Context, userID util.UUID, connectionID util.UUID) (ConnectionResult, error) {
	user, err := s.store.GetUser(userID)
	if err != nil {
		return ConnectionResult{}, err
	}
	if user.Status != model.UserStatusActive {
		return ConnectionResult{}, access.ErrForbidden
	}
	connection, err := s.store.GetConnection(connectionID)
	if err != nil {
		return ConnectionResult{}, err
	}
	if connection.UserID != user.ID || connection.DesiredStatus == model.ConnectionStatusDeleted {
		return ConnectionResult{}, access.ErrForbidden
	}
	nodes := map[util.UUID]model.Node{}
	for _, node := range s.store.ListNodes() {
		nodes[node.ID] = node
	}
	node, ok := nodes[connection.NodeID]
	if !ok {
		return ConnectionResult{}, access.ValidationError("node not found")
	}
	updated, err := s.manager.DeleteConnection(ctx, connection, node)
	if err != nil {
		return ConnectionResult{}, err
	}
	return ConnectionResult{Node: node, Connection: updated, Status: "deleted"}, nil
}
