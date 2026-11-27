package cascade

import (
	"context"
	"laz/internal/common/util"
)

// Store publishes routing only after the remote application has succeeded.
// Callers hold the operation's multi-node lock through publication or rollback.
type Store interface {
	CascadeState(context.Context) (State, error)
	SaveCascadeHost(context.Context, util.UUID, util.UUID, string) error
	PublishCascade(context.Context, Plan) error
	RemoveCascade(context.Context, util.UUID) error
}
