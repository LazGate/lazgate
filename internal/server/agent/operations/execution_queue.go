package operations

import (
	"context"
	"laz/internal/common/util"
)

type ExecutionState string
type WaitReason string

const (
	ExecutionWaiting ExecutionState = "waiting"
	ExecutionRunning ExecutionState = "running"
	ExecutionRetry   ExecutionState = "retry"
	WaitWorker       WaitReason     = "worker"
	WaitSchedule     WaitReason     = "schedule"
	WaitRetry        WaitReason     = "retry"
	WaitConfirmation WaitReason     = "confirmation"
	WaitSync         WaitReason     = "sync"
	WaitLease        WaitReason     = "lease_expired"
	WaitExecution    WaitReason     = "executing"
)

// ExecutionTask is a read-only projection. Payloads and command results are never exposed.
type ExecutionTask struct {
	ID            util.UUID      `json:"id"`
	Type          string         `json:"type"`
	NodeID        util.UUID      `json:"node_id"`
	NodeName      string         `json:"node_name"`
	OperationID   util.UUID      `json:"operation_id"`
	State         ExecutionState `json:"state"`
	WaitReason    WaitReason     `json:"wait_reason"`
	CreatedAtMS   int64          `json:"created_at_ms"`
	NextAttemptMS int64          `json:"next_attempt_ms,omitempty"`
	Attempts      int64          `json:"attempts"`
	LastError     string         `json:"last_error,omitempty"`
}

type ExecutionQueue interface {
	ListExecutionQueue(context.Context, int) ([]ExecutionTask, bool, error)
}
