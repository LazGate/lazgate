package provisioning

import (
	"context"
	"encoding/json"
	"time"

	"laz/internal/common/util"
)

type FactStatus string

const (
	FactConfirmed   FactStatus = "confirmed"
	FactAbsent      FactStatus = "absent"
	FactUnavailable FactStatus = "unavailable"
	FactStale       FactStatus = "stale"
	FactError       FactStatus = "error"
)

type ServerFact struct {
	ID         string          `json:"id"`
	Status     FactStatus      `json:"status"`
	ObservedAt time.Time       `json:"observed_at"`
	Source     string          `json:"source"`
	Value      json.RawMessage `json:"value,omitempty"`
}
type ServerSnapshot struct {
	Host       string       `json:"host"`
	Port       int          `json:"port"`
	User       string       `json:"user"`
	NodeID     util.UUID    `json:"node_id,omitzero"`
	ObservedAt time.Time    `json:"observed_at"`
	Facts      []ServerFact `json:"facts"`
}
type snapshotKey struct{}

func WithServerSnapshot(ctx context.Context, s ServerSnapshot) context.Context {
	return context.WithValue(ctx, snapshotKey{}, s)
}
func AcceptedSnapshot(ctx context.Context) *ServerSnapshot {
	s, ok := ctx.Value(snapshotKey{}).(ServerSnapshot)
	if !ok {
		return nil
	}
	return &s
}

// SnapshotValue only reuses confirmed observations while they are fresh. A reboot
// or explicit recovery marks them stale; the caller then performs its own probe.
func SnapshotValue(ctx context.Context, id string, value any) bool {
	s := AcceptedSnapshot(ctx)
	if s == nil {
		return false
	}
	for _, fact := range s.Facts {
		if fact.ID == id && fact.Status == FactConfirmed && time.Since(fact.ObservedAt) <= 180*time.Second {
			return json.Unmarshal(fact.Value, value) == nil
		}
	}
	return false
}
