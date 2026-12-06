package transport

import (
	"bytes"
	"context"
	"testing"
	"time"

	"laz/internal/common/queue"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/common/encryption"
)

func TestTransactionalBinaryPayloads(t *testing.T) {
	for _, key := range []string{"", "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"} {
		t.Run(key, func(t *testing.T) {
			raw, err := queue.OpenSQLite(t.TempDir() + "/queue.db")
			if err != nil {
				t.Fatal(err)
			}
			defer raw.Close()
			s, err := New(raw, key)
			if err != nil {
				t.Fatal(err)
			}
			box, err := encryption.New(key)
			if err != nil {
				t.Fatal(err)
			}
			ctx := context.Background()
			payload := []byte{0, 255, 128, 1, 0}
			msg := queue.Message{ID: testID("binary-tx"), ActorID: queue.ServerActorID, Payload: payload, ResultPayload: payload, ExpirationBase: time.Now()}
			tx, err := s.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			if err := s.enqueueOutboxTx(ctx, tx, msg); err != nil {
				t.Fatal(err)
			}
			if err := tx.Commit(); err != nil {
				t.Fatal(err)
			}
			check := func(want []byte) {
				t.Helper()
				var storedPayload, storedResult []byte
				var payloadType, resultType string
				if err := s.db.QueryRow("select payload,result,typeof(payload),typeof(result) from transport_outbox_messages where id=?", msg.ID).Scan(&storedPayload, &storedResult, &payloadType, &resultType); err != nil {
					t.Fatal(err)
				}
				if payloadType != "blob" || (want != nil && resultType != "blob") || (want == nil && resultType != "null" && resultType != "blob") {
					t.Fatalf("storage types: %s/%s", payloadType, resultType)
				}
				if key != "" && bytes.Equal(storedPayload, payload) {
					t.Fatal("plaintext stored with encryption enabled")
				}
				decoded, err := box.Decrypt(storedPayload)
				if err != nil || !bytes.Equal(decoded, payload) {
					t.Fatalf("payload roundtrip: %v", err)
				}
				decoded, err = box.Decrypt(storedResult)
				if err != nil || !bytes.Equal(decoded, want) {
					t.Fatalf("result roundtrip: %v", err)
				}
			}
			check(payload)
			for _, status := range []queue.Status{queue.StatusPending, queue.StatusApplied, queue.StatusAcked, queue.StatusExpired} {
				if _, err := s.db.Exec("update transport_outbox_messages set status='pending' where id=?", msg.ID); err != nil {
					t.Fatal(err)
				}
				output := []byte{255, 0, 2}
				if err := s.Complete(ctx, msg, workqueue.Result{Status: status, Output: output, RetryAt: time.Now().Add(time.Hour)}); err != nil {
					t.Fatal(err)
				}
				if status == queue.StatusExpired {
					output = nil
				}
				check(output)
			}
			tx, err = s.db.BeginTx(ctx, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback()
			msg.Payload = []byte("replacement")
			if err := s.enqueueOutboxTx(ctx, tx, msg); err != nil {
				t.Fatal(err)
			}
			if err := tx.Rollback(); err != nil {
				t.Fatal(err)
			}
			check(nil)
		})
	}
}
