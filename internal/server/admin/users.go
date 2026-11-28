package admin

import (
	"context"
	"strings"

	"laz/internal/common/util"
	"laz/internal/server/common/apperrors"
	"laz/internal/server/common/connections"
	"laz/internal/server/common/model"
)

type ValidationError = apperrors.ValidationError

type ConnectionCreator interface {
	SelectEnrollmentNodes(nodeIDs []util.UUID) ([]model.Node, error)
	CreateEnrollmentConnection(ctx context.Context, node model.Node, user model.User, name string, groupID util.UUID) (connections.ConnectionResult, error)
}

type UserStore interface {
	ListPolicyTags() []model.PolicyTag
	CreateUserWithPolicies(model.User, []util.UUID) (model.User, error)
	GetUser(id util.UUID) (model.User, error)
	Summary(userID util.UUID) (model.UserSummary, error)
}

type Users struct {
	store             UserStore
	connectionCreator ConnectionCreator
}

func NewUsers(st UserStore, connectionCreator ConnectionCreator) *Users {
	return &Users{store: st, connectionCreator: connectionCreator}
}

type CreateUserInput struct {
	PolicyIDs   []util.UUID
	Username    string
	DisplayName string
}

func (input CreateUserInput) Validate() error {
	return model.ValidateName("username", input.Username)
}

func (s *Users) CreateUser(input CreateUserInput) (model.User, error) {
	if err := input.Validate(); err != nil {
		return model.User{}, err
	}
	return s.store.CreateUserWithPolicies(model.User{Username: strings.TrimSpace(input.Username), DisplayName: strings.TrimSpace(input.DisplayName)}, input.PolicyIDs)
}

type EnrollmentInput struct {
	PolicyIDs      []util.UUID
	Username       string
	DisplayName    string
	ConnectionName string
	NodeIDs        []util.UUID
}

func (input EnrollmentInput) Validate() error {
	if err := model.ValidateName("username", input.Username); err != nil {
		return err
	}
	if len(input.NodeIDs) > 0 {
		return model.ValidateName("connection_name", input.ConnectionName)
	}
	return nil
}

type EnrollmentResult struct {
	User       model.User
	NodeCount  int
	Results    []EnrollmentNodeResult
	Successes  int
	Partial    bool
	Summary    model.UserSummary
	SummaryErr error
}

type EnrollmentNodeResult struct {
	Node       model.Node
	Status     string
	Connection model.Connection
	Err        error
}

func (s *Users) Enroll(ctx context.Context, input EnrollmentInput) (EnrollmentResult, error) {
	if err := input.Validate(); err != nil {
		return EnrollmentResult{}, err
	}
	available := map[util.UUID]model.PolicyTag{}
	for _, tag := range s.store.ListPolicyTags() {
		if tag.Status == model.StatusActive {
			available[tag.ID] = tag
		}
	}
	tags := []model.PolicyTag{}
	for _, id := range input.PolicyIDs {
		tag, ok := available[id]
		if !ok {
			return EnrollmentResult{}, ValidationError("Выбранная политика удалена или не найдена")
		}
		tags = append(tags, tag)
	}
	policy := model.MergeConnectionPolicies(tags)
	allowed := map[util.UUID]bool{}
	for _, id := range policy.AllowedNodeIDs {
		allowed[id] = true
	}
	wanted := map[util.UUID]bool{}
	for _, id := range input.NodeIDs {
		if !allowed[id] {
			return EnrollmentResult{}, ValidationError("Сервер не разрешён выбранными политиками")
		}
		wanted[id] = true
	}
	if policy.ConnectionLimit != model.ConnectionLimitUnlimited && len(wanted) > policy.ConnectionLimit {
		return EnrollmentResult{}, ValidationError("Превышен общий лимит подключений выбранных политик")
	}
	var nodes []model.Node
	if len(wanted) > 0 {
		var err error
		nodes, err = s.connectionCreator.SelectEnrollmentNodes(input.NodeIDs)
		if err != nil {
			return EnrollmentResult{}, err
		}
	}
	user, err := s.CreateUser(CreateUserInput{Username: input.Username, DisplayName: input.DisplayName, PolicyIDs: input.PolicyIDs})
	if err != nil {
		return EnrollmentResult{}, err
	}
	result := EnrollmentResult{User: user, NodeCount: len(nodes)}
	groupID := util.New()
	for _, node := range nodes {
		item := EnrollmentNodeResult{Node: node}
		created, createErr := s.connectionCreator.CreateEnrollmentConnection(ctx, node, user, strings.TrimSpace(input.ConnectionName), groupID)
		if createErr != nil {
			item.Status, item.Err = "error", createErr
		} else {
			result.Successes++
			item.Status, item.Connection = "created", created.Connection
		}
		result.Results = append(result.Results, item)
	}
	result.Partial = result.Successes != len(nodes)
	result.Summary, result.SummaryErr = s.store.Summary(user.ID)
	return result, nil
}
