package queue

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"
)

func TestSQLiteBinaryPayloads(t *testing.T) {
	s, err := OpenSQLite(t.TempDir() + "/queue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	testBinaryPayloads(t, s)
}

func testBinaryPayloads(t *testing.T, s *SQLStore) {
	t.Helper()
	ctx := context.Background()
	for i, payload := range [][]byte{nil, {}, {0, 255, 128, 0, 1}, bytes.Repeat([]byte{0, 255, 42}, 65536)} {
		id := testID(fmt.Sprintf("binary-%d", i))
		actor := testID("binary-actor")
		msg := Message{ID: id, ActorID: actor, Payload: payload, ResultPayload: payload, ExpirationBase: time.Now()}
		if err := s.Enqueue(ctx, msg); err != nil {
			t.Fatal(err)
		}
		var stored, result []byte
		if err := s.queryRow(ctx, "select payload,result from transport_outbox_messages where actor_id=? and id=?", actor, id).Scan(&stored, &result); err != nil || !bytes.Equal(stored, payload) || !bytes.Equal(result, payload) {
			t.Fatalf("raw binary roundtrip %d: %v", i, err)
		}
		items, err := s.LeasePending(ctx, actor, 1, time.Hour, ExpirationPolicy{DefaultLifetime: time.Hour})
		if err != nil || len(items) != 1 || !bytes.Equal(items[0].Payload, payload) || !bytes.Equal(items[0].ResultPayload, payload) {
			t.Fatalf("lease binary roundtrip %d: %v", i, err)
		}
		if err := s.MarkAcked(ctx, id, payload); err != nil {
			t.Fatal(err)
		}
		if err := s.queryRow(ctx, "select result from transport_outbox_messages where actor_id=? and id=?", actor, id).Scan(&result); err != nil || !bytes.Equal(result, payload) {
			t.Fatalf("ack binary roundtrip: %v", err)
		}
		if claimed, err := s.BeginProcessing(ctx, actor, id, "binary"); err != nil || !claimed {
			t.Fatal(claimed, err)
		}
		if err := s.CompleteProcessing(ctx, actor, id, "binary", StatusSucceeded, payload, ""); err != nil {
			t.Fatal(err)
		}
		processed, ok, err := s.GetProcessedResult(ctx, actor, id)
		if err != nil || !ok || !bytes.Equal(processed.Result, payload) {
			t.Fatalf("processed binary roundtrip: %v", err)
		}
	}
}

func TestProcessedRejectsNonBinaryResult(t *testing.T) {
	s, err := OpenSQLite(t.TempDir() + "/queue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	actor, id := testID("binary-actor"), testID("bad-result")
	if claimed, err := s.BeginProcessing(ctx, actor, id, "binary"); err != nil || !claimed {
		t.Fatal(claimed, err)
	}
	if err := s.CompleteProcessing(ctx, actor, id, "binary", StatusSucceeded, nil, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.exec(ctx, "update transport_processed_messages set result=42 where actor_id=? and id=?", actor, id); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.GetProcessedResult(ctx, actor, id); err == nil || ok {
		t.Fatalf("non-binary result accepted: %v %v", ok, err)
	}
}
