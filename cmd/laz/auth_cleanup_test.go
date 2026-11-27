package main

import (
	"context"
	"testing"
	"time"

	"laz/internal/server/common/tasks"
)

type authCleanupStore struct {
	calls int
}

func (s *authCleanupStore) CleanupAuthSessionsBatch(context.Context, time.Time) (int, int, error) {
	s.calls++
	if s.calls == 1 {
		return 500, 1000, nil
	}
	return 0, 0, nil
}

func TestAuthCleanupDailySchedule(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	r := tasks.New()
	s := &authCleanupStore{}
	cleanupAuthHistory(tasks.WithRegistry(ctx, r), s, nil)
	if s.calls != 2 {
		t.Fatalf("unexpected cleanup calls: %d", s.calls)
	}
	for _, task := range r.Snapshot() {
		if task.ID != tasks.AuthCleanup {
			continue
		}
		if task.Last == nil || task.Last.Status != tasks.Success || task.Last.DeletedSessions != 500 || task.Last.DeletedTokens != 1000 {
			t.Fatal(task)
		}
		if task.NextAt == nil || task.NextAt.Sub(task.Last.FinishedAt) < 24*time.Hour-time.Second {
			t.Fatal("cleanup not scheduled daily", task.NextAt)
		}
		return
	}
	t.Fatal("cleanup not registered")
}
