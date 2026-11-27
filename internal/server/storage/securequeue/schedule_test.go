package securequeue

import (
	"context"
	"laz/internal/common/queue"
	"testing"
	"time"
)

func TestScheduleForwarding(t *testing.T) {
	s, err := queue.OpenSQLite(t.TempDir() + "/queue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	wrapped, err := WrapSecrets(s, encryptionTestKey)
	if err != nil {
		t.Fatal(err)
	}
	secure := wrapped.(*SecureStore)
	wake := s.OutboxWakeup()
	if secure.OutboxWakeup() != wake {
		t.Fatal("wrapper did not forward channel")
	}
	actor := testID("schedule")
	policy := queue.ExpirationPolicy{DefaultLifetime: time.Hour}
	if got, err := secure.NextOutboxWake(context.Background(), actor, policy); err != nil || !got.IsZero() {
		t.Fatal(got, err)
	}
	for range 100 {
		secure.NotifyOutbox()
	}
	select {
	case <-wake:
	default:
		t.Fatal("missing wakeup")
	}
	select {
	case <-wake:
		t.Fatal("wakeups did not coalesce")
	default:
	}
	msg := batchMessage("pending")
	msg.AvailableAt = time.Now().Add(time.Minute)
	if err := secure.Enqueue(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	expected, err := s.NextOutboxWake(context.Background(), msg.ActorID, policy)
	if err != nil {
		t.Fatal(err)
	}
	got, err := secure.NextOutboxWake(context.Background(), msg.ActorID, policy)
	if err != nil || !got.Equal(expected) || got.IsZero() {
		t.Fatal(got, expected, err)
	}
}
