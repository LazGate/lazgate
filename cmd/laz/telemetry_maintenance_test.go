package main

import (
	"context"
	"errors"
	"laz/internal/server/common/tasks"
	"testing"
	"time"
)

type maintenanceStore struct {
	cancel                 context.CancelFunc
	aggregations, cleanups int
}

func (s *maintenanceStore) AggregateTelemetryBatch(context.Context, time.Time) (int, error) {
	s.aggregations++
	if s.aggregations == 4 {
		s.cancel()
	}
	return 500, nil
}
func (s *maintenanceStore) CleanupTelemetryBatch(context.Context, time.Time) (int, error) {
	s.cleanups++
	return 0, nil
}
func TestTelemetryCleanupDoesNotRepeatForEveryAggregation(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	st := &maintenanceStore{cancel: cancel}
	tracker := tasks.New()
	ctx = tasks.WithRegistry(ctx, tracker)
	cleanupTelemetry(ctx, st)
	if st.aggregations != 4 || st.cleanups != 1 {
		t.Fatalf("aggregation=%d cleanup=%d", st.aggregations, st.cleanups)
	}
	for _, task := range tracker.Snapshot()[:2] {
		if task.State != tasks.Waiting || task.Last == nil || task.Last.Status != tasks.Success || task.NextAt == nil {
			t.Fatalf("maintenance not observed: %+v", task)
		}
	}
}

func TestTelemetryMaintenanceDelay(t *testing.T) {
	for _, tc := range []struct {
		n    int
		err  error
		want time.Duration
	}{
		{0, nil, time.Hour}, {500, nil, 100 * time.Millisecond}, {1, nil, 100 * time.Millisecond}, {0, errors.New("db"), time.Minute},
	} {
		if got := telemetryMaintenanceDelay(tc.n, tc.err); got != tc.want {
			t.Fatalf("got %v want %v", got, tc.want)
		}
	}
}
