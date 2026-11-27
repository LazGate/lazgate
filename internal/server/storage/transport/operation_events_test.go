package transport

import (
	"context"
	"encoding/json"
	"laz/internal/server/common/model"
	"slices"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	workqueue "laz/internal/server/agent/operations"
)

func TestOperationEventsFanOutAndNotifyOnlyInitiator(t *testing.T) {
	for _, state := range []string{"done", "restored", "restore_failed", "failed"} {
		t.Run(state, func(t *testing.T) {
			_, s := newTestStores(t)
			s.SetOperationRecipients(func() []util.UUID { return []util.UUID{testID("one"), testID("two"), testID("one")} })
			ctx := context.Background()
			msg := queue.Message{ID: testID("restart"), ActorID: queue.ServerActorID, Type: workqueue.RestartVPN, ExpirationBase: time.Now()}
			op := workqueue.Operation{ID: testID("op"), NodeID: testID("node"), NodeName: "VPN", Kind: "hysteria2.restart", Initiator: testID("one")}
			if err := s.StartOperation(ctx, op, "node:node", msg); err != nil {
				t.Fatal(err)
			}
			if err := s.Complete(ctx, msg, workqueue.Result{Status: queue.StatusApplied, OperationState: state}); err != nil {
				t.Fatal(err)
			}
			ids := map[util.UUID]bool{}
			for _, recipient := range []string{"one", "two"} {
				events, err := collectDeliveredEvents(s, "admin:"+testID(recipient).String(), 10)
				events = slices.DeleteFunc(events, func(e model.Event) bool { return e.Type == "notifications.changed" })
				if err != nil || len(events) != 2 {
					t.Fatalf("%s: %v %v", recipient, events, err)
				}
				notices := 0
				for _, e := range events {
					if ids[e.ID] {
						t.Fatal("recipients share delivery record")
					}
					ids[e.ID] = true
					var p struct {
						Notify      bool      `json:"notify"`
						OperationID util.UUID `json:"operation_id"`
					}
					if err := json.Unmarshal([]byte(e.PayloadJSON), &p); err != nil {
						t.Fatal(err)
					}
					if p.OperationID != testID("op") || e.Type != "operations.changed" {
						t.Fatal(e)
					}
					if p.Notify {
						notices++
						if e.Message == "" {
							t.Fatal("empty notice")
						}
					}
				}
				want := 0
				if recipient == "one" {
					want = 1
				}
				if notices != want {
					t.Fatalf("%s notices=%d", recipient, notices)
				}
			}
		})
	}
}

func TestOperationAndEventsRollbackTogether(t *testing.T) {
	q, s := newTestStores(t)
	s.SetOperationRecipients(func() []util.UUID { return []util.UUID{testID("one")} })
	if _, err := q.DB().Exec("drop table server_events"); err != nil {
		t.Fatal(err)
	}
	err := s.StartOperation(context.Background(), workqueue.Operation{ID: testID("op"), NodeID: testID("node"), Initiator: testID("one")}, "lock", queue.Message{ID: testID("msg"), ActorID: queue.ServerActorID, ExpirationBase: time.Now()})
	if err == nil {
		t.Fatal("event failure ignored")
	}
	var count int
	if err := q.DB().QueryRow("select count(*) from server_operations").Scan(&count); err != nil || count != 0 {
		t.Fatal(count, err)
	}
}
