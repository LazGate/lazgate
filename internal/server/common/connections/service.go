package connections

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/common/actor"
	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
)

var ErrUnsupportedNodeType = errors.New("unsupported node type")

type Store interface {
	GetConnectionGroup(id util.UUID) (model.ConnectionGroup, error)
	GetUser(id util.UUID) (model.User, error)
	CreateConnectionBundle(model.ConnectionBundle) (model.ConnectionBundle, error)
	GetConnection(id util.UUID) (model.Connection, error)
	UpdateConnectionDesiredStatus(id util.UUID, status model.ConnectionStatus) (model.Connection, error)
	ListNodes() []model.Node
}

// Preparer builds credentials and client configurations without persisting them.
type Preparer func(model.Node, model.Connection) (model.ConnectionBundle, error)

type Service struct {
	store     Store
	preparers map[model.NodeType]Preparer
	transport transportstore.Store
}

func New(st Store, preparers map[model.NodeType]Preparer) *Service {
	registered := make(map[model.NodeType]Preparer, len(preparers))
	for kind, prepare := range preparers {
		registered[kind] = prepare
	}
	return &Service{store: st, preparers: registered, transport: transportstore.NopStore{}}
}

func (s *Service) SetTransport(v transportstore.Store) {
	if v == nil {
		v = transportstore.NopStore{}
	}
	s.transport = v
}

type ConnectionInput struct {
	GroupID  util.UUID
	UserID   util.UUID
	Node     model.Node
	Protocol model.Protocol
	Name     string
}

type ConnectionResult struct {
	Connection model.Connection
}

func (s *Service) CreateEnrollmentConnection(ctx context.Context, node model.Node, user model.User, name string, groupID util.UUID) (ConnectionResult, error) {
	protocol := EnrollmentProtocolForNode(node)
	if protocol == "" {
		return ConnectionResult{}, fmt.Errorf("unsupported node type %s", node.Type)
	}
	return s.CreateConnection(ctx, ConnectionInput{GroupID: groupID, UserID: user.ID, Node: node, Protocol: protocol, Name: name})
}

func (s *Service) CreateConnection(ctx context.Context, input ConnectionInput) (ConnectionResult, error) {
	if u, e := s.store.GetUser(input.UserID); e == nil && u.System {
		return ConnectionResult{}, errors.New("system connections are managed through cascade routing")
	}
	return s.createConnection(ctx, input, util.New())
}

// EnsureSystemConnection is internal-only and supports replay of a durable step.
func (s *Service) EnsureSystemConnection(ctx context.Context, input ConnectionInput, id util.UUID) (model.Connection, error) {
	u, err := s.store.GetUser(input.UserID)
	if err != nil {
		return model.Connection{}, err
	}
	if !u.System || id.IsZero() {
		return model.Connection{}, errors.New("system connection requires a system user and stable ID")
	}
	if c, e := s.store.GetConnection(id); e == nil {
		if c.UserID != u.ID || c.NodeID != input.Node.ID || c.DesiredStatus != model.ConnectionStatusActive {
			return model.Connection{}, errors.New("system connection identity conflict")
		}
		return c, s.enqueueAuthRefresh(ctx, c)
	}
	r, err := s.createConnection(ctx, input, id)
	return r.Connection, err
}

func (s *Service) createConnection(ctx context.Context, input ConnectionInput, id util.UUID) (ConnectionResult, error) {
	if !input.GroupID.IsZero() {
		group, err := s.store.GetConnectionGroup(input.GroupID)
		if err != nil {
			return ConnectionResult{}, err
		}
		if group.UserID != input.UserID {
			return ConnectionResult{}, storageerrors.ErrNotFound
		}
		input.Name = group.Name
	}
	name := strings.TrimSpace(input.Name)
	if err := model.ValidateName("name", name); err != nil {
		return ConnectionResult{}, err
	}
	if input.Protocol != EnrollmentProtocolForNode(input.Node) {
		return ConnectionResult{}, errors.New("unsupported protocol/node type combination")
	}
	user, err := s.store.GetUser(input.UserID)
	if err != nil {
		return ConnectionResult{}, err
	}
	if user.Status != model.UserStatusActive {
		return ConnectionResult{}, errors.New("user is not active")
	}
	connection := model.Connection{ID: id, UserID: user.ID, NodeID: input.Node.ID, Name: name, Protocol: input.Protocol, DesiredStatus: model.ConnectionStatusActive, AppliedStatus: model.ConnectionStatusAbsent}
	prepare := s.preparers[input.Node.Type]
	if prepare == nil {
		return ConnectionResult{}, ErrUnsupportedNodeType
	}
	bundle, err := prepare(input.Node, connection)
	if err != nil {
		return ConnectionResult{}, err
	}
	bundle.GroupID = input.GroupID
	bundle, err = s.store.CreateConnectionBundle(bundle)
	if err != nil {
		return ConnectionResult{}, err
	}
	if user.System {
		return ConnectionResult{Connection: bundle.Connection}, s.enqueueAuthRefresh(ctx, bundle.Connection)
	}
	return ConnectionResult{Connection: bundle.Connection}, s.EnsureEnrollmentRefresh(ctx, bundle.Connection)
}

// EnsureEnrollmentRefresh schedules access for a saved enrollment. Its ID is
// stable for the desired revision, so retries also handle an ambiguous enqueue.
func (s *Service) EnsureEnrollmentRefresh(ctx context.Context, c model.Connection) error {
	if c.DesiredStatus != model.ConnectionStatusActive || !c.Pending() {
		return nil
	}
	m := authRefreshMessage(ctx, c)
	m.ID = c.ID.Derive(fmt.Sprintf("enrollment-refresh:%d", c.DesiredVersionMS))
	return s.transport.EnqueueIfAbsent(ctx, m)
}

func (s *Service) SetConnectionStatus(ctx context.Context, connection model.Connection, node model.Node, desired model.ConnectionStatus, _ string) (model.Connection, error) {
	if EnrollmentProtocolForNode(node) == "" {
		return model.Connection{}, ErrUnsupportedNodeType
	}
	if desired != model.ConnectionStatusActive && desired != model.ConnectionStatusHeld {
		return model.Connection{}, errors.New("unsupported connection status")
	}
	updated, err := s.store.UpdateConnectionDesiredStatus(connection.ID, desired)
	if err != nil {
		return model.Connection{}, err
	}
	return updated, s.enqueueAuthRefresh(ctx, updated)
}

func (s *Service) DeleteConnection(ctx context.Context, connection model.Connection, node model.Node) (model.Connection, error) {
	if EnrollmentProtocolForNode(node) == "" {
		return model.Connection{}, ErrUnsupportedNodeType
	}
	updated, err := s.store.UpdateConnectionDesiredStatus(connection.ID, model.ConnectionStatusDeleted)
	if err != nil {
		return model.Connection{}, err
	}
	return updated, s.enqueueAuthRefresh(ctx, updated)
}

func (s *Service) enqueueAuthRefresh(ctx context.Context, connection model.Connection) error {
	return s.transport.Enqueue(ctx, authRefreshMessage(ctx, connection))
}

func authRefreshMessage(ctx context.Context, c model.Connection) transportstore.Message {
	principal, _ := actor.FromContext(ctx)
	return workqueue.NewAuthRefreshMessage(workqueue.AuthRefreshPayload{Initiator: principal.IdentityID, NodeID: c.NodeID, UserID: c.UserID, SnapshotVersionMS: c.DesiredVersionMS})
}

// Keep long-running system operations recoverable after an earlier refresh
// expired. A deterministic time bucket bounds duplicates across retries/restarts.
func (s *Service) EnsureSystemRefresh(ctx context.Context, c model.Connection) error {
	u, err := s.store.GetUser(c.UserID)
	if err != nil {
		return err
	}
	if !u.System {
		return errors.New("system connection required")
	}
	m := workqueue.NewAuthRefreshMessage(workqueue.AuthRefreshPayload{NodeID: c.NodeID, UserID: c.UserID, SnapshotVersionMS: c.DesiredVersionMS})
	m.ID = c.ID.Derive(fmt.Sprintf("refresh:%d:%d", c.DesiredVersionMS, time.Now().Unix()/600))
	return s.transport.EnqueueIfAbsent(ctx, m)
}

func (s *Service) SelectEnrollmentNodes(nodeIDs []util.UUID) ([]model.Node, error) {
	byID := map[util.UUID]model.Node{}
	for _, node := range s.store.ListNodes() {
		byID[node.ID] = node
	}
	if len(nodeIDs) == 0 {
		return nil, errors.New("node_ids are required")
	}
	var nodes []model.Node
	seen := map[util.UUID]bool{}
	for _, id := range nodeIDs {
		if id.IsZero() || seen[id] {
			continue
		}
		seen[id] = true
		node, ok := byID[id]
		if !ok || (node.Status != model.StatusActive && node.Status != model.StatusMaintenance) || EnrollmentProtocolForNode(node) == "" {
			return nil, fmt.Errorf("node %s is unavailable", id)
		}
		nodes = append(nodes, node)
	}
	if len(nodes) == 0 {
		return nil, errors.New("no nodes selected")
	}
	return nodes, nil
}

func EnrollmentProtocolForNode(node model.Node) model.Protocol {
	switch node.Type {
	case model.NodeTypeNativeMasque:
		return model.ProtocolMasque
	case model.NodeTypeNativeAmneziaWG:
		return model.ProtocolAmneziaWG
	case model.NodeTypeNativeHy2, model.NodeTypeNativeShoes:
		return model.ProtocolHysteria2
	default:
		return ""
	}
}
