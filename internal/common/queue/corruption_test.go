package queue

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestMessageEncodingRejectsInvalidData(t *testing.T) {
	for _, raw := range []any{"text", int64(42), float64(1.5), true} {
		var payload binaryPayload
		if err := payload.Scan(raw); !errors.Is(err, errMessageEncoding) {
			t.Fatalf("invalid queue storage type accepted: %T: %v", raw, err)
		}
	}
}

func TestCorruptEncodingQuarantinesOnlyDamagedMessage(t *testing.T) {
	{
		st, err := OpenSQLite(t.TempDir() + "/queue.db")
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		ctx := context.Background()
		table := "transport_outbox_messages"
		enqueue := st.Enqueue
		lease := st.LeasePending
		for _, id := range []string{"bad", "good"} {
			if err := enqueue(ctx, Message{ID: testID(id), ActorID: testID("a"), Payload: []byte("payload"), ExpirationBase: time.Now()}); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := st.db.Exec(`update `+table+` set payload='not a blob' where id=?`, testID("bad")); err != nil {
			t.Fatal(err)
		}
		msgs, err := lease(ctx, testID("a"), 10, time.Minute, ExpirationPolicy{DefaultLifetime: time.Hour})
		if err != nil || len(msgs) != 1 || msgs[0].ID != testID("good") {
			t.Fatalf("%+v %v", msgs, err)
		}
		var status string
		st.db.QueryRow(`select status from `+table+` where id=?`, testID("bad")).Scan(&status)
		if status != "failed" {
			t.Fatal(status)
		}
	}
}
