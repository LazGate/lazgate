package transport

import (
	"context"
	"laz/internal/common/util"
)

// Compatibility entry point; identical admission and fencing to the common command.
func (s *Store) RetryDNS(ctx context.Context, id util.UUID) error {
	op, err := s.GetOperation(ctx, id)
	if err != nil {
		return err
	}
	return s.ContinueOperation(ctx, id, op.Initiator, op.AttemptID)
}
