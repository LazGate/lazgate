package admin

import (
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

// PolicyStore declares the persistence operations required by this consumer.
type PolicyStore interface {
	GetUser(id util.UUID) (model.User, error)
	ListNodes() []model.Node
	SaveAccessPolicy(model.PolicyTag, []util.UUID) (model.PolicyTag, error)
}
