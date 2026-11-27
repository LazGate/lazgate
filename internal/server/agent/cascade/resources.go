package cascade

import (
	"context"
	"errors"

	"laz/internal/common/util"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
)

// Re-read after reservation: another operation may have published a new link
// between the initial snapshot and acquiring its endpoints. Reservations only
// grow and are retained through rollback, so the relevant topology stabilizes.
func (s *Service) reserveParticipants(ctx context.Context, p *operations.CascadeUpdate, state domain.State) (domain.State, error) {
	if s.ReserveNodes == nil {
		return state, errors.New("cascade resource reservation is unavailable")
	}
	st, err := s.stateStore()
	if err != nil {
		return state, err
	}
	held := map[util.UUID]bool{}
	for {
		if err := ctx.Err(); err != nil {
			return state, err
		}
		ids := state.OperationNodes(p.NodeID, p.Plan.Link.ExitNodeID)
		missing := false
		for _, id := range ids {
			if !held[id] {
				missing = true
				break
			}
		}
		if !missing {
			return state, nil
		}
		if err := s.ReserveNodes(ctx, p.OperationID, ids); err != nil {
			return state, err
		}
		for _, id := range ids {
			held[id] = true
		}
		state, err = st.CascadeState(ctx)
		if err != nil {
			return state, err
		}
	}
}
