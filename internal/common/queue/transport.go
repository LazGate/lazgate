package queue

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"time"
)

const TrafficLifetime = 14 * 24 * time.Hour

// ServerActorID identifies the local server queue scope, not an event topic.
var ServerActorID = util.MustParse("00000000-0000-4000-8000-000000000001")

func (m Message) ValidateIdentity() error {
	if m.ID.IsZero() {
		return errors.New("message ID is required")
	}
	if m.ActorID.IsZero() {
		return errors.New("actor ID is required")
	}
	return nil
}

func (m Message) ValidateExpiry() error {
	if m.ExpirationBase.IsZero() || m.ExpirationBase.UnixMilli() <= 0 {
		return errors.New("message expiration_base is required")
	}
	return nil
}

func TerminalAt(status Status, now time.Time) any {
	switch status {
	case StatusApplied, StatusAcked, StatusFailed, StatusExpired, StatusSuperseded:
		return now.UnixMilli()
	default:
		return nil
	}
}

type Status string

const (
	StatusProcessing  Status = "processing"
	StatusUnprocessed Status = "unprocessed"
	StatusSucceeded   Status = "succeeded"
	StatusPending     Status = "pending"
	StatusInFlight    Status = "in_flight"
	StatusApplied     Status = "applied"
	StatusAcked       Status = "acked"
	StatusFailed      Status = "failed"
	StatusExpired     Status = "expired"
	StatusSuperseded  Status = "superseded"
)

type Message struct {
	ID             util.UUID
	ActorID        util.UUID
	Type           string
	Payload        []byte
	Status         Status
	AvailableAt    time.Time
	ExpirationBase time.Time
	// Deadline is computed by the consumer policy on lease; it is never persisted.
	Deadline      time.Time
	CreatedAt     time.Time
	UpdatedAt     time.Time
	ResultPayload []byte
	Error         string
}

type CleanupPolicy struct {
	Processed          ProcessedCleanupPolicy
	TelemetryRetention time.Duration
	AuthAckedTTL       time.Duration
	AuthSupersededTTL  time.Duration
	AuthFailedTTL      time.Duration
	RuntimeAckedTTL    time.Duration
	RuntimeFailedTTL   time.Duration
	OnlineAckedTTL     time.Duration
	OnlineFailedTTL    time.Duration
	TrafficAckedTTL    time.Duration
	TrafficFailedTTL   time.Duration
	DefaultAckedTTL    time.Duration
	DefaultFailedTTL   time.Duration
	DefaultExpiredTTL  time.Duration
}

func DefaultCleanupPolicy() CleanupPolicy {
	return CleanupPolicy{
		Processed:          DefaultProcessedCleanupPolicy(),
		TelemetryRetention: TrafficLifetime,
		AuthAckedTTL:       15 * time.Minute,
		AuthSupersededTTL:  5 * time.Minute,
		AuthFailedTTL:      time.Hour,
		RuntimeAckedTTL:    time.Hour,
		RuntimeFailedTTL:   24 * time.Hour,
		OnlineAckedTTL:     5 * time.Minute,
		OnlineFailedTTL:    15 * time.Minute,
		TrafficAckedTTL:    time.Hour,
		TrafficFailedTTL:   7 * 24 * time.Hour,
		DefaultAckedTTL:    time.Hour,
		DefaultFailedTTL:   24 * time.Hour,
		DefaultExpiredTTL:  time.Hour,
	}
}

type Store interface {
	Quarantine(context.Context, Message, string) error
	Enqueue(ctx context.Context, msg Message) error
	EnqueueIfAbsent(ctx context.Context, msg Message) error
	LeasePending(ctx context.Context, actor util.UUID, limit int, leaseFor time.Duration, policy ExpirationPolicy) ([]Message, error)
	MarkApplied(ctx context.Context, id util.UUID, result []byte) error
	MarkAcked(ctx context.Context, id util.UUID, result []byte) error
	MarkFailed(ctx context.Context, id util.UUID, errMsg string, retryAt time.Time) error
	MarkExpired(ctx context.Context, id util.UUID, errMsg string) error
	BeginProcessing(ctx context.Context, actor util.UUID, messageID util.UUID, typ string) (bool, error)
	ResetProcessing(ctx context.Context) error
	ReleaseProcessing(ctx context.Context, actor util.UUID, messageID util.UUID) error
	GetProcessedResult(ctx context.Context, actor util.UUID, messageID util.UUID) (ProcessedMessage, bool, error)
	CompleteProcessing(ctx context.Context, actor util.UUID, messageID util.UUID, typ string, status Status, result []byte, errMsg string) error
	RequeueExpiredLeases(ctx context.Context, actor util.UUID, policy ExpirationPolicy) error
	Cleanup(ctx context.Context, policy CleanupPolicy) error
	Close() error
}

// ProcessedMessage tracks receiver-side processing. It is not an execution queue.
type ProcessedMessage struct {
	ProcessedAt time.Time
	ActorID     util.UUID
	MessageID   util.UUID
	Type        string
	Status      Status
	Result      []byte
	Error       string
}

type NopStore struct{}

func (NopStore) Quarantine(context.Context, Message, string) error { return nil }

func (NopStore) Enqueue(context.Context, Message) error         { return nil }
func (NopStore) EnqueueIfAbsent(context.Context, Message) error { return nil }
func (NopStore) LeasePending(context.Context, util.UUID, int, time.Duration, ExpirationPolicy) ([]Message, error) {
	return nil, nil
}
func (NopStore) MarkApplied(context.Context, util.UUID, []byte) error           { return nil }
func (NopStore) MarkAcked(context.Context, util.UUID, []byte) error             { return nil }
func (NopStore) MarkFailed(context.Context, util.UUID, string, time.Time) error { return nil }
func (NopStore) MarkExpired(context.Context, util.UUID, string) error           { return nil }
func (NopStore) GetProcessedResult(context.Context, util.UUID, util.UUID) (ProcessedMessage, bool, error) {
	return ProcessedMessage{}, false, nil
}
func (NopStore) CompleteProcessing(context.Context, util.UUID, util.UUID, string, Status, []byte, string) error {
	return nil
}
func (NopStore) RequeueExpiredLeases(context.Context, util.UUID, ExpirationPolicy) error { return nil }
func (NopStore) Cleanup(context.Context, CleanupPolicy) error                            { return nil }
func (NopStore) Close() error                                                            { return nil }

func (NopStore) BeginProcessing(context.Context, util.UUID, util.UUID, string) (bool, error) {
	return true, nil
}
func (NopStore) ResetProcessing(context.Context) error                         { return nil }
func (NopStore) ReleaseProcessing(context.Context, util.UUID, util.UUID) error { return nil }
