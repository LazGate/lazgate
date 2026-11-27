package main

import (
	"context"
	"time"
)

type telemetryMaintenanceStore interface {
	AggregateTelemetryBatch(context.Context, time.Time) (int, error)
	CleanupTelemetryBatch(context.Context, time.Time) (int, error)
}
