package operations

import (
	"context"
	"errors"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning"
)

var ErrOperationBusy = errors.New("server already has an active operation")

type Operation struct {
	AdmissionConfiguration *Configuration         `json:"-"`
	ReleaseVersion         string                 `json:"release_version,omitempty"`
	InputSettingsURL       string                 `json:"input_settings_url,omitempty"`
	Reinstallation         ContinuationCapability `json:"reinstallation"`
	Continuation           ContinuationCapability `json:"continuation"`
	AttemptID              util.UUID              `json:"attempt_id,omitempty"`
	Attempts               []OperationAttempt     `json:"attempts,omitempty"`

	RelatedNodeIDs     []util.UUID                  `json:"related_node_ids,omitempty"`
	CleanupOperationID util.UUID                    `json:"cleanup_operation_id,omitempty"`
	WaitReason         string                       `json:"wait_reason,omitempty"`
	RetryAtMS          int64                        `json:"retry_at_ms,omitempty"`
	Snapshot           *provisioning.ServerSnapshot `json:"snapshot,omitempty"`
	CancelRequested    bool                         `json:"cancel_requested,omitempty"`
	Actions            []provisioning.Action        `json:"actions,omitempty"`
	PlannedSteps       []string                     `json:"planned_steps,omitempty"`
	CascadeID          util.UUID                    `json:"cascade_id,omitempty"`
	// LockNodeIDs includes every server whose configuration the operation may change.
	LockNodeIDs  []util.UUID     `json:"-"`
	ID           util.UUID       `json:"id"`
	NodeID       util.UUID       `json:"node_id"`
	NodeName     string          `json:"node_name"`
	Kind         string          `json:"kind"`
	Initiator    util.UUID       `json:"initiator"`
	State        string          `json:"state"`
	CurrentStep  string          `json:"current_step"`
	StartedAtMS  int64           `json:"started_at_ms"`
	FinishedAtMS int64           `json:"finished_at_ms,omitempty"`
	Steps        []OperationStep `json:"steps,omitempty"`
}

type OperationStep struct {
	AttemptID     util.UUID `json:"attempt_id,omitempty"`
	Type          string    `json:"type"`
	State         string    `json:"state"`
	Reason        string    `json:"reason,omitempty"`
	CompletedAtMS int64     `json:"completed_at_ms"`
}

type OperationJournal interface {
	ReserveBootstrap(context.Context, Operation, string) error
	FinishBootstrap(context.Context, util.UUID, util.UUID, string, *queue.Message) error
	StartOperation(context.Context, Operation, string, queue.Message) error
	GetOperation(context.Context, util.UUID) (Operation, error)
	ListOperations(context.Context, util.UUID) ([]Operation, error)
	ListReleaseOperations(context.Context) ([]Operation, error)
	ListActiveOperations(context.Context) ([]Operation, error)
	ActiveOperation(context.Context, util.UUID) (Operation, error)
	OperationDraft(context.Context, util.UUID) (SettingsUpdate, error)
	RetryRollback(context.Context, util.UUID) error
}
