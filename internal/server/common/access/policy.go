package access

import (
	"laz/internal/common/util"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
)

type Store interface {
	GetUser(util.UUID) (model.User, error)
	ListPolicyTags() []model.PolicyTag
	ListUserPolicyTags(util.UUID) []model.UserPolicyTag
	CountActiveConnectionsForUser(util.UUID) (int, error)
	ListNodes() []model.Node
}
type Service struct{ store Store }

func New(st Store) *Service { return &Service{store: st} }
func (s *Service) EffectivePolicy(userID util.UUID) model.EffectiveConnectionPolicy {
	tagByID := map[util.UUID]model.PolicyTag{}
	for _, tag := range s.store.ListPolicyTags() {
		if tag.Status == model.StatusActive {
			tagByID[tag.ID] = tag
		}
	}
	tags := []model.PolicyTag{}
	for _, assignment := range s.store.ListUserPolicyTags(userID) {
		tag, ok := tagByID[assignment.TagID]
		if !ok {
			continue
		}
		tags = append(tags, tag)
	}
	return model.MergeConnectionPolicies(tags)
}

func (s *Service) ValidateNewConnections(userID util.UUID, nodeIDs []util.UUID) error {
	user, err := s.store.GetUser(userID)
	if err != nil {
		return err
	}
	if user.Status != model.UserStatusActive {
		return ErrForbidden
	}
	policy := s.EffectivePolicy(userID)
	if policy.ConnectionLimit == 0 {
		return ErrForbidden
	}
	nodes, err := s.AllowedNodes(policy, nodeIDs)
	if err != nil {
		return err
	}
	return s.CheckConnectionLimit(userID, policy.ConnectionLimit, len(nodes))
}

func (s *Service) CheckConnectionLimit(userID util.UUID, limit, requested int) error {
	if limit == model.ConnectionLimitUnlimited {
		return nil
	}
	active, err := s.store.CountActiveConnectionsForUser(userID)
	if err != nil {
		return err
	}
	if active+requested > limit {
		return ErrConnectionLimitReached
	}
	return nil
}

func (s *Service) AllowedNodes(policy model.EffectiveConnectionPolicy, requested []util.UUID) ([]model.Node, error) {
	allowed := map[util.UUID]bool{}
	for _, id := range policy.AllowedNodeIDs {
		allowed[id] = true
	}
	wanted := map[util.UUID]bool{}
	for _, id := range requested {
		if !id.IsZero() {
			wanted[id] = true
		}
	}
	if len(wanted) == 0 {
		return nil, ValidationError("node_ids are required")
	}
	var out []model.Node
	for _, node := range s.store.ListNodes() {
		if (node.Status == model.StatusActive || node.Status == model.StatusMaintenance) && allowed[node.ID] && wanted[node.ID] && connections.EnrollmentProtocolForNode(node) != "" {
			out = append(out, node)
		}
	}
	if len(out) != len(wanted) {
		return nil, ErrForbidden
	}
	return out, nil
}
