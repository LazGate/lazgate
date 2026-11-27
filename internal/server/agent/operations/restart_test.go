package operations

import (
	"context"
	"errors"
	"testing"
	"time"

	"laz/internal/common/queue"
)

func TestRestartRetriesWithSameIDThenRecordsOutcome(t *testing.T) {
	message := (RestartPayload{ID: testID("restart-id"), NodeID: testID("node"), Deadline: time.Now().Add(time.Minute)}).Message()
	attempts := 0
	handler := RestartHandler(func(_ context.Context, payload RestartPayload) (string, error) {
		if payload.ID != message.ID {
			t.Fatalf("request ID changed: %s", payload.ID)
		}
		attempts++
		if attempts == 1 {
			return "", errors.New("offline")
		}
		return "", nil
	})
	if r, err := handler.Handle(context.Background(), message); err == nil || r.RetryAt.IsZero() {
		t.Fatalf("offline: %+v, %v", r, err)
	}
	if r, err := handler.Handle(context.Background(), message); err != nil || r.Status != queue.StatusApplied || len(r.Events) != 1 {
		t.Fatalf("confirmed: %+v, %v", r, err)
	}
}

func TestExpiredRestartIsNotSent(t *testing.T) {
	message := (RestartPayload{ID: testID("expired"), Deadline: time.Now().Add(-time.Second)}).Message()
	handler := RestartHandler(func(context.Context, RestartPayload) (string, error) {
		t.Fatal("expired restart sent to agent")
		return "", nil
	})
	r, err := handler.Handle(context.Background(), message)
	if err != nil || r.Status != queue.StatusFailed || r.PublicReason == "" {
		t.Fatalf("expired: %+v, %v", r, err)
	}
}
