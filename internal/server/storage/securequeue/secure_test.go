package securequeue

import (
	"context"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/encryption"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const encryptionTestKey = "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f"

func testID(label string) util.UUID { return queue.ServerActorID.Derive(label) }
func batchMessage(name string) queue.Message {
	return queue.Message{ID: testID(name), ActorID: testID("batch-actor"), Type: "batch-test", Payload: []byte(name), ExpirationBase: time.Now()}
}
func batchRead(t *testing.T, st *queue.SQLStore, msg queue.Message) queue.Message {
	t.Helper()
	err := st.DB().QueryRow("select payload,result from transport_outbox_messages where actor_id=? and id=?", msg.ActorID, msg.ID).Scan(&msg.Payload, &msg.ResultPayload)
	if err != nil {
		t.Fatal(err)
	}
	return msg
}
func TestInitialKeyVerificationDoesNotModifyMessagesOnWrongKey(t *testing.T) {
	st, err := queue.OpenSQLite(t.TempDir() + "/queue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	box, err := encryption.New(encryptionTestKey)
	if err != nil {
		t.Fatal(err)
	}
	payload, err := box.Encrypt([]byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	if err := st.Enqueue(ctx, queue.Message{ID: testID("existing"), ActorID: testID("a"), Payload: payload, ExpirationBase: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := WrapSecrets(st, strings.Repeat("ab", 32)); err == nil {
		t.Fatal("wrong key accepted before verifier creation")
	}
	secure, err := WrapSecrets(st, encryptionTestKey)
	if err != nil {
		t.Fatal(err)
	}
	items, err := secure.LeasePending(ctx, testID("a"), 1, time.Minute, queue.ExpirationPolicy{DefaultLifetime: time.Hour})
	if err != nil || len(items) != 1 || string(items[0].Payload) != "secret" {
		t.Fatalf("message damaged: %v %v", items, err)
	}
}

func TestEncryptedCorruptionAndWrongKey(t *testing.T) {
	st, err := queue.OpenSQLite(t.TempDir() + "/queue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	secure, err := WrapSecrets(st, encryptionTestKey)
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"bad", "good"} {
		if err := secure.Enqueue(ctx, queue.Message{ID: testID(id), ActorID: testID("a"), Payload: []byte("secret"), ExpirationBase: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.DB().Exec(`update transport_outbox_messages set payload=? where id=?`, []byte("enc:v1:broken"), testID("bad")); err != nil {
		t.Fatal(err)
	}
	msgs, err := secure.LeasePending(ctx, testID("a"), 10, time.Minute, queue.ExpirationPolicy{DefaultLifetime: time.Hour})
	if err != nil || len(msgs) != 1 || string(msgs[0].Payload) != "secret" {
		t.Fatalf("%+v %v", msgs, err)
	}
	if _, err := WrapSecrets(st, strings.Repeat("ab", 32)); err == nil {
		t.Fatal("wrong key accepted")
	}
	if _, err := WrapSecrets(st, ""); err == nil {
		t.Fatal("missing key accepted")
	}
	if claimed, err := secure.BeginProcessing(ctx, testID("a"), testID("dedup"), "type"); err != nil || !claimed {
		t.Fatal(claimed, err)
	}
	if err := secure.CompleteProcessing(ctx, testID("a"), testID("dedup"), "type", queue.StatusSucceeded, []byte("ok"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`update transport_processed_messages set result=? where id=?`, []byte("enc:v1:broken"), testID("dedup")); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := secure.GetProcessedResult(ctx, testID("a"), testID("dedup")); err == nil || ok {
		t.Fatalf("corrupt dedup accepted: %v %v", ok, err)
	}
}

func TestProcessedLogEncryptionWithoutOutbox(t *testing.T) {
	s, err := queue.OpenSQLite(t.TempDir() + "/queue.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	actor, id := testID("key-actor"), testID("key-result")
	box, err := encryption.New(encryptionTestKey)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := box.Encrypt([]byte("saved reply"))
	if err != nil {
		t.Fatal(err)
	}
	if claimed, err := s.BeginProcessing(ctx, actor, id, "edit_server_config"); err != nil || !claimed {
		t.Fatal(claimed, err)
	}
	if err := s.CompleteProcessing(ctx, actor, id, "edit_server_config", queue.StatusSucceeded, raw, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := WrapSecrets(s, strings.Repeat("ab", 32)); err == nil {
		t.Fatal("wrong key accepted for result-only database")
	}
	secure, err := WrapSecrets(s, encryptionTestKey)
	if err != nil {
		t.Fatal(err)
	}
	got, ok, err := secure.GetProcessedResult(ctx, actor, id)
	if err != nil || !ok || string(got.Result) != "saved reply" {
		t.Fatalf("encrypted replay: %+v %v", got, err)
	}
}

func TestSecureBatchStore(t *testing.T) {
	st, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "batch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	wrapped, err := WrapSecrets(st, strings.Repeat("ab", 32))
	if err != nil {
		t.Fatal(err)
	}
	secure := wrapped.(*SecureStore)
	ctx := context.Background()
	m := batchMessage("secret-batch")
	m.ResultPayload = []byte("initial result")
	messages := []queue.Message{m}
	if err := secure.EnqueueBatchIfAbsent(ctx, messages); err != nil {
		t.Fatal(err)
	}
	raw := batchRead(t, st, m)
	if !strings.HasPrefix(string(raw.Payload), "enc:") || !strings.HasPrefix(string(raw.ResultPayload), "enc:") {
		t.Fatal("batch payloads are not encrypted")
	}
	leased, err := secure.LeasePending(ctx, m.ActorID, 1, time.Minute, queue.ExpirationPolicy{DefaultLifetime: time.Hour})
	if err != nil || len(leased) != 1 || string(leased[0].Payload) != string(m.Payload) || string(leased[0].ResultPayload) != "initial result" {
		t.Fatalf("secure round trip: %+v err=%v", leased, err)
	}
	acks := []queue.Acknowledgement{{ID: m.ID, Result: []byte("ack result")}}
	if err := secure.MarkAckedBatch(ctx, acks); err != nil {
		t.Fatal(err)
	}
	raw = batchRead(t, st, m)
	decoded, err := secure.reveal(raw)
	if err != nil || string(decoded.ResultPayload) != "ack result" || !strings.HasPrefix(string(raw.ResultPayload), "enc:") {
		t.Fatalf("secure ack round trip: %+v err=%v", decoded, err)
	}
	if string(messages[0].Payload) != string(m.Payload) || string(acks[0].Result) != "ack result" {
		t.Fatal("batch mutated caller data")
	}
	if err := secure.MarkAckedBatch(ctx, []queue.Acknowledgement{{ID: m.ID}, {ID: util.UUID{}}}); err == nil {
		t.Fatal("secure batch accepted invalid ID")
	}
	unsupported := &SecureStore{inner: queue.NopStore{}, box: secure.box}
	if unsupported.EnqueueBatchIfAbsent(ctx, messages) == nil || unsupported.MarkAckedBatch(ctx, acks) == nil {
		t.Fatal("unsupported store accepted batch")
	}
}
