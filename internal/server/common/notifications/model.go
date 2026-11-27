package notifications

import (
	"context"
	"laz/internal/common/util"
	"laz/internal/server/common/problems"
	"time"
)

const Retention = 30 * 24 * time.Hour

type Phase string

const (
	Opened   Phase = "opened"
	Resolved Phase = "resolved"
	Restored Phase = "restored"
)

type Item struct {
	ID          util.UUID     `json:"id"`
	Kind        problems.Kind `json:"kind"`
	Phase       Phase         `json:"phase"`
	Subject     string        `json:"subject"`
	ProblemID   util.UUID     `json:"problem_id,omitempty"`
	NodeID      util.UUID     `json:"node_id,omitempty"`
	OperationID util.UUID     `json:"operation_id,omitempty"`
	CreatedMS   int64         `json:"created_ms"`
	Read        bool          `json:"read"`
}
type Page struct {
	Items   []Item `json:"items"`
	HasMore bool   `json:"has_more"`
	Unread  int    `json:"unread"`
}
type Store interface {
	UnreadNotifications(context.Context, util.UUID) (int, error)
	ListNotifications(context.Context, util.UUID, bool, int) (Page, error)
	ReadNotifications(context.Context, util.UUID, util.UUID) error
}
