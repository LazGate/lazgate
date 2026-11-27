package transport

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	workqueue "laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

func testID(label string) util.UUID {
	return util.UUID(uuid.NewSHA1(uuid.NameSpaceOID, []byte(label)))
}

func TestEventUUIDStorage(t *testing.T) {
	q, s := newTestStores(t)
	entityID := util.New()
	event, err := s.CreateEvent(model.Event{Topic: "admin:notifications", EntityID: entityID})
	if err != nil {
		t.Fatal(err)
	}
	if event.ID.IsZero() {
		t.Fatal("missing generated event ID")
	}
	var idType, entityType string
	var idLength, entityLength int
	if err := q.DB().QueryRow(`select typeof(id),length(id),typeof(entity_id),length(entity_id) from server_events where id=?`, event.ID).Scan(&idType, &idLength, &entityType, &entityLength); err != nil {
		t.Fatal(err)
	}
	if idType != "blob" || entityType != "blob" || idLength != 16 || entityLength != 16 {
		t.Fatalf("event UUID storage: %s/%d %s/%d", idType, idLength, entityType, entityLength)
	}
	items, err := collectDeliveredEvents(s, event.Topic, 10)
	if err != nil || len(items) != 1 || items[0].ID != event.ID || items[0].EntityID != entityID {
		t.Fatalf("event round trip: %+v %v", items, err)
	}
}

func TestBootstrapUsesStoredUUID(t *testing.T) {
	q, err := queue.OpenSQLite(t.TempDir() + "/bootstrap.db")
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	s, err := New(q, "000102030405060708090a0b0c0d0e0f101112131415161718191a1b1c1d1e1f")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	op := workqueue.Operation{ID: util.New(), Initiator: util.New()}
	if err := s.ReserveBootstrap(ctx, op, "host:test"); err != nil {
		t.Fatal(err)
	}
	var messageID util.UUID
	if err := q.DB().QueryRow(`select current_message_id from server_operations where id=?`, op.ID).Scan(&messageID); err != nil {
		t.Fatal(err)
	}
	if messageID.IsZero() || messageID == op.ID {
		t.Fatal("bootstrap must have an independent UUID")
	}
	if err := s.FinishBootstrap(ctx, op.ID, util.UUID{}, "failed", nil); err != nil {
		t.Fatal(err)
	}
	var resultID util.UUID
	if err := q.DB().QueryRow(`select message_id from server_operation_results where operation_id=?`, op.ID).Scan(&resultID); err != nil {
		t.Fatal(err)
	}
	if resultID != messageID {
		t.Fatal("bootstrap completion did not reuse stored UUID")
	}
}
