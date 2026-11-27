package queue

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestTelemetryPayloadRemovedAtAbsoluteDeadline(t *testing.T) {
	st, err := OpenSQLite(filepath.Join(t.TempDir(), "transport.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	for _, typ := range []string{"traffic_batch", "vpn_state"} {
		if err = st.EnqueueIfAbsent(ctx, Message{ID: testID(typ), ActorID: testID("n"), Type: typ, Status: StatusPending, AvailableAt: time.Now(), ExpirationBase: time.Now().Add(-TrafficLifetime - time.Second), Payload: []byte("{}")}); err != nil {
			t.Fatal(err)
		}
	}
	if err = st.Cleanup(ctx, DefaultCleanupPolicy()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err = st.DB().QueryRow("select count(*) from transport_outbox_messages").Scan(&count); err != nil || count != 0 {
		t.Fatalf("expired payload retained: %d %v", count, err)
	}
}
