package client

import (
	"context"

	"laz/internal/common/util"
	"laz/internal/server/common/access"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
)

type Service struct {
	*access.Service
	store   Store
	manager ConnectionManager
}

type Store interface {
	GetUser(id util.UUID) (model.User, error)
	GetConnection(id util.UUID) (model.Connection, error)
	ListConnections() []model.Connection
	ListPolicyTags() []model.PolicyTag
	ListUserPolicyTags(userID util.UUID) []model.UserPolicyTag
	CountActiveConnectionsForUser(userID util.UUID) (int, error)
	ListNodes() []model.Node
}

type ConnectionManager interface {
	CreateEnrollmentConnection(ctx context.Context, node model.Node, user model.User, name string) (connections.ConnectionResult, error)
	DeleteConnection(ctx context.Context, connection model.Connection, node model.Node) (model.Connection, error)
}

func New(st Store, manager ConnectionManager) *Service {
	return &Service{Service: access.New(st), store: st, manager: manager}
}

// ValidateNewConnections applies the same grants to admin and self-service creation.

type CreateConnectionInput struct {
	UserID         util.UUID
	ConnectionName string
	NodeIDs        []util.UUID
}

type CreateConnectionResult struct {
	Results []ConnectionResult
	Partial bool
}

type ConnectionResult struct {
	Node        model.Node
	Connection  model.Connection
	ConfigCount int
	Status      string
	Err         error
}

func (s *Service) CreateConnections(ctx context.Context, input CreateConnectionInput) (CreateConnectionResult, error) {
	user, err := s.store.GetUser(input.UserID)
	if err != nil {
		return CreateConnectionResult{}, err
	}
	if user.Status != model.UserStatusActive {
		return CreateConnectionResult{}, access.ErrForbidden
	}
	if err := model.ValidateName("connection_name", input.ConnectionName); err != nil {
		return CreateConnectionResult{}, err
	}
	name := input.ConnectionName
	policy := s.EffectivePolicy(user.ID)
	if policy.ConnectionLimit == 0 {
		return CreateConnectionResult{}, access.ErrForbidden
	}
	nodes, err := s.AllowedNodes(policy, input.NodeIDs)
	if err != nil {
		return CreateConnectionResult{}, err
	}
	if err = s.CheckConnectionLimit(user.ID, policy.ConnectionLimit, len(nodes)); err != nil {
		return CreateConnectionResult{}, err
	}
	result := CreateConnectionResult{Results: make([]ConnectionResult, 0, len(nodes))}
	for _, node := range nodes {
		item := ConnectionResult{Node: node, Status: "created"}
		created, createErr := s.manager.CreateEnrollmentConnection(ctx, node, user, name)
		if createErr != nil {
			item.Status, item.Err, result.Partial = "error", createErr, true
		} else {
			item.Connection, item.ConfigCount = created.Connection, len(created.Configs)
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
