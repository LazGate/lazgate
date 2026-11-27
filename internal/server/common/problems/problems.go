// Package problems describes persistent, actionable failures, not a log stream.
package problems

import (
	"context"
	"log/slog"
	"time"

	"laz/internal/common/diagnostics"
	"laz/internal/common/util"
)

type Kind string

const (
	Background   Kind = "background"
	Operation    Kind = "operation"
	Rollback     Kind = "rollback"
	Connection   Kind = "connection"
	VPN          Kind = "vpn"
	Request      Kind = "request"
	Availability Kind = "availability"
)

type State string

const (
	Active    State = "active"
	Resolved  State = "resolved"
	Closed    State = "closed"
	Retention       = 30 * 24 * time.Hour
)

type Problem struct {
	ID          util.UUID `json:"id"`
	Kind        Kind      `json:"kind"`
	Subject     string    `json:"subject"`
	NodeID      util.UUID `json:"node_id,omitempty"`
	OperationID util.UUID `json:"operation_id,omitempty"`
	Detail      string    `json:"detail"`
	State       State     `json:"state"`
	FirstMS     int64     `json:"first_ms"`
	LastMS      int64     `json:"last_ms"`
	Count       int64     `json:"count"`
	ClosedMS    int64     `json:"closed_ms"`
	ClosedBy    string    `json:"closed_by"`
	Resolution  string    `json:"resolution"`
}
type Observation struct {
	Key                 string
	Kind                Kind
	Subject, Detail     string
	NodeID, OperationID util.UUID
	// A condition is one continuous outage; checking it again is not another failure.
	Condition bool
	// Token makes repeated publication of the same operation result idempotent.
	Token string
}
type Store interface {
	ReportProblem(context.Context, Observation) error
	ResolveProblem(context.Context, string, string) error
	ListProblems(context.Context, State, int) ([]Problem, bool, error)
	GetProblem(context.Context, util.UUID) (Problem, error)
	CloseProblem(context.Context, util.UUID, string) error
	CleanupProblems(context.Context, time.Time) error
}

func Task(ctx context.Context, st Store, task string, err error) {
	if st == nil || ctx.Err() != nil {
		return
	}
	if err == nil {
		SaveError(st.ResolveProblem(ctx, "task:"+task, "task_succeeded"))
		return
	}
	SaveError(st.ReportProblem(ctx, Observation{Key: "task:" + task, Kind: Background, Subject: task, Detail: diagnostics.Text(err.Error())}))
}

func SaveError(err error) {
	if err != nil {
		slog.Error("cannot persist problem journal", "error", diagnostics.Text(err.Error()))
	}
}
