package main

import (
	"context"
	"time"
)

// AuthCleanupStore declares the persistence operations required by this consumer.
type AuthCleanupStore interface {
	CleanupAuthSessionsBatch(context.Context, time.Time) (int, int, error)
}
