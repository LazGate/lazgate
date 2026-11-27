package queue

import (
	"bytes"
	"context"
	"github.com/google/uuid"
	"laz/internal/common/persistence"
	"laz/internal/common/util"
	"testing"
	"time"
)

func testID(label string) util.UUID {
	return util.UUID(uuid.NewSHA1(uuid.NameSpaceOID, []byte(label)))
}

func TestUUIDStorageAndScopeIsolation(t *testing.T) {
	s, err := OpenSQLite(t.TempDir() + "/uuid.db")
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ctx := context.Background()
	id, actor := util.New(), util.New()
	for _, scope := range []util.UUID{actor, ServerActorID} {
		if err := s.Enqueue(ctx, Message{ID: id, ActorID: scope, ExpirationBase: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	var idType, actorType string
	var idLength, actorLength int
	if err := s.db.QueryRow(`select typeof(id),length(id),typeof(actor_id),length(actor_id) from transport_outbox_messages limit 1`).Scan(&idType, &idLength, &actorType, &actorLength); err != nil {
		t.Fatal(err)
	}
	if idType != "blob" || actorType != "blob" || idLength != 16 || actorLength != 16 {
		t.Fatalf("UUID storage: %s/%d %s/%d", idType, idLength, actorType, actorLength)
	}
	for _, invalid := range []any{id.String(), []byte{1, 2, 3}} {
		if _, err := s.db.Exec(`update transport_outbox_messages set id=? where actor_id=?`, invalid, actor); err == nil {
			t.Fatalf("database accepted non-BLOB16 ID: %T", invalid)
		}
	}
	for _, scope := range []util.UUID{actor, ServerActorID} {
		items, err := s.LeasePending(ctx, scope, 10, time.Minute, ExpirationPolicy{DefaultLifetime: time.Hour})
		if err != nil || len(items) != 1 || items[0].ID != id || items[0].ActorID != scope {
			t.Fatalf("round trip: %+v %v", items, err)
		}
	}
	for _, message := range []Message{{ID: id}, {ActorID: actor}} {
		message.ExpirationBase = time.Now()
		if err := s.Enqueue(ctx, message); err == nil {
			t.Fatal("accepted absent UUID")
		}
	}
	if _, err := s.LeasePending(ctx, util.UUID{}, 1, time.Minute, ExpirationPolicy{DefaultLifetime: time.Hour}); err == nil {
		t.Fatal("accepted absent actor")
	}
	if err := s.MarkAcked(ctx, util.UUID{}, nil); err == nil {
		t.Fatal("accepted absent message")
	}
}

func TestUUIDSQLArguments(t *testing.T) {
	id := util.New()
	for _, dialect := range []persistence.Dialect{persistence.DialectSQLite, persistence.DialectPostgres} {
		args := SQLArgs(dialect, []any{id, util.UUID{}, "topic"})
		if args[1] != nil || args[2] != "topic" {
			t.Fatalf("unexpected arguments: %#v", args)
		}
		if dialect == persistence.DialectPostgres {
			if args[0] != id.String() {
				t.Fatal(args[0])
			}
		} else if raw, ok := args[0].([]byte); !ok || !bytes.Equal(raw, id.Bytes()) {
			t.Fatal(args[0])
		}
	}
}
