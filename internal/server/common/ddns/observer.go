package ddns

import (
	"context"
	"laz/internal/common/util"
)

// Observer sees request metadata and HTTP status only, never headers or bodies.
type Observer func(context.Context, string, string, string) (func(int, error) error, error)
type observerKey struct{}

func WithObserver(ctx context.Context, observer Observer) context.Context {
	return context.WithValue(ctx, observerKey{}, observer)
}

// PlanObservation contains only verified DNS address records and their target.
type PlanObservation struct {
	PlanID    util.UUID `json:"plan_id"`
	EntryID   util.UUID `json:"entry_id"`
	Name      string    `json:"name"`
	EntryName string    `json:"entry_name"`
	Desired   []Record  `json:"desired"`
	Observed  []Record  `json:"observed"`
}
type planObserverKey struct{}

func WithPlanObserver(ctx context.Context, observe func(PlanObservation)) context.Context {
	return context.WithValue(ctx, planObserverKey{}, observe)
}
