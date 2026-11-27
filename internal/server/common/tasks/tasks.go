// Package tasks observes background work without controlling its schedule.
package tasks

import (
	"context"
	"errors"
	"sync"
	"time"

	"laz/internal/common/diagnostics"
)

type ID string

type State string
type ResultStatus string

const (
	Waiting   State        = "waiting"
	Running   State        = "running"
	Success   ResultStatus = "success"
	Failure   ResultStatus = "error"
	Cancelled ResultStatus = "cancelled"
)

const (
	Aggregation      ID = "telemetry_aggregation"
	TelemetryCleanup ID = "telemetry_cleanup"
	OperationCleanup ID = "operation_cleanup"
	TransportCleanup ID = "transport_cleanup"
	EventCleanup     ID = "event_cleanup"
	ProblemCleanup   ID = "problem_cleanup"
	AuthCleanup      ID = "auth_cleanup"
	NodeMonitor      ID = "node_monitor"
	Queue            ID = "queue_worker"
	Availability     ID = "availability_monitor"
)

type Result struct {
	DeletedSessions int          `json:"deleted_sessions,omitempty"`
	DeletedTokens   int          `json:"deleted_tokens,omitempty"`
	StartedAt       time.Time    `json:"started_at"`
	FinishedAt      time.Time    `json:"finished_at"`
	DurationMS      int64        `json:"duration_ms"`
	Status          ResultStatus `json:"status"`
	Error           string       `json:"error,omitempty"`
}

type Task struct {
	ID        ID         `json:"id"`
	State     State      `json:"state"`
	StartedAt *time.Time `json:"started_at,omitempty"`
	Last      *Result    `json:"last,omitempty"`
	NextAt    *time.Time `json:"next_at,omitempty"`
	OnWork    bool       `json:"on_work"`
}

type Registry struct {
	mu    sync.Mutex
	items map[ID]Task
}

var order = []ID{Aggregation, TelemetryCleanup, OperationCleanup, TransportCleanup, EventCleanup, ProblemCleanup, AuthCleanup, NodeMonitor, Queue, Availability}

func (r *Registry) EndAuthCleanup(err error, sessions, tokens int) {
	r.End(AuthCleanup, err)
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.items[AuthCleanup]
	if v.Last != nil {
		v.Last.DeletedSessions = sessions
		v.Last.DeletedTokens = tokens
	}
}

func New() *Registry {
	r := &Registry{items: make(map[ID]Task)}
	for _, id := range order {
		r.items[id] = Task{ID: id, State: Waiting, OnWork: id == Queue}
	}
	return r
}

type contextKey struct{}

func WithRegistry(ctx context.Context, r *Registry) context.Context {
	return context.WithValue(ctx, contextKey{}, r)
}
func FromContext(ctx context.Context) *Registry {
	r, _ := ctx.Value(contextKey{}).(*Registry)
	return r
}

func (r *Registry) Begin(id ID) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.items[id]
	if !ok {
		return
	}
	now := time.Now()
	v.State = Running
	v.StartedAt = &now
	v.NextAt = nil
	r.items[id] = v
}

func (r *Registry) End(id ID, err error) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.items[id]
	if !ok || v.StartedAt == nil {
		return
	}
	now := time.Now()
	result := &Result{StartedAt: *v.StartedAt, FinishedAt: now, DurationMS: now.Sub(*v.StartedAt).Milliseconds(), Status: Success}
	if err != nil {
		result.Status = Failure
		result.Error = diagnostics.Text(err.Error())
	}
	if errors.Is(err, context.Canceled) {
		result.Status = Cancelled
		result.Error = ""
	}
	v.Last = result
	v.State = Waiting
	v.StartedAt = nil
	r.items[id] = v
}

func (r *Registry) Schedule(id ID, next time.Time) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	v, ok := r.items[id]
	if !ok {
		return
	}
	v.NextAt = &next
	r.items[id] = v
}

func (r *Registry) Snapshot() []Task {
	items := make([]Task, 0, len(order))
	if r == nil {
		return items
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, id := range order {
		v := r.items[id]
		if v.Last != nil {
			result := *v.Last
			v.Last = &result
		}
		if v.StartedAt != nil {
			t := *v.StartedAt
			v.StartedAt = &t
		}
		if v.NextAt != nil {
			t := *v.NextAt
			v.NextAt = &t
		}
		items = append(items, v)
	}
	return items
}
