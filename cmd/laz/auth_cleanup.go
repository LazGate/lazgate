package main

import (
	"context"
	"time"

	"laz/internal/server/common/problems"
	"laz/internal/server/common/tasks"
)

func cleanupAuthHistory(ctx context.Context, st AuthCleanupStore, journal problems.Store) {
	tracker := tasks.FromContext(ctx)
	for ctx.Err() == nil {
		tracker.Begin(tasks.AuthCleanup)
		at := time.Now()
		var sessions, tokens int
		var err error
		for ctx.Err() == nil {
			var n, m int
			n, m, err = st.CleanupAuthSessionsBatch(ctx, at)
			sessions += n
			tokens += m
			if err != nil || n == 0 {
				break
			}
		}
		if err == nil {
			err = ctx.Err()
		}
		tracker.EndAuthCleanup(err, sessions, tokens)
		problems.Task(ctx, journal, "auth_cleanup", err)
		next := time.Now().Add(24 * time.Hour)
		tracker.Schedule(tasks.AuthCleanup, next)
		timer := time.NewTimer(time.Until(next))
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}
