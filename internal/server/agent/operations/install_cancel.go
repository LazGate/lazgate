package operations

import (
	"context"
	"errors"
	"laz/internal/common/queue"
	"laz/internal/common/util"
)

type InstallationCancellation interface {
	InstallationCancelled(context.Context, util.UUID) (bool, error)
}
type InstallationControl interface {
	InstallationCancellation
	RetryInstallation(context.Context, util.UUID) error
	CancelInstallation(context.Context, util.UUID) error
}
type CancellationHandler interface {
	HandleCancellation(context.Context, queue.Message) (Result, error)
}

var ErrInstallationCancelled = errors.New("installation cancellation requested")
