package operations

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type bootstrapCompletion struct {
	node    util.UUID
	reason  string
	message *queue.Message
}
type bootstrapJournal struct {
	OperationJournal
	done chan bootstrapCompletion
}

func (j bootstrapJournal) FinishBootstrap(_ context.Context, _ util.UUID, node util.UUID, reason string, message *queue.Message) error {
	j.done <- bootstrapCompletion{node, reason, message}
	return nil
}
func TestBootstrapSurvivesRequestCancellationAndPersistsSafeOutcome(t *testing.T) {
	for _, fail := range []bool{false, true} {
		t.Run(map[bool]string{false: "queued", true: "failed"}[fail], func(t *testing.T) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			node := util.New()
			op := Operation{ID: util.New(), Initiator: util.New()}
			journal := bootstrapJournal{done: make(chan bootstrapCompletion, 1)}
			events := make(chan model.Event, 1)
			StartBootstrap(ctx, journal, op, func(ctx context.Context) (util.UUID, *queue.Message, error) {
				if ctx.Err() != nil {
					return node, nil, ctx.Err()
				}
				if fail {
					return node, nil, errors.New("unable to authenticate: private credential")
				}
				return node, &queue.Message{ID: util.New(), Type: "install.next"}, nil
			}, func(_ context.Context, e model.Event) model.Event { events <- e; return e })
			select {
			case result := <-journal.done:
				if result.node != node || (result.message == nil) != fail || (result.reason != "") != fail {
					t.Fatalf("unexpected completion: %+v", result)
				}
				if strings.Contains(result.reason, "private credential") {
					t.Fatal("bootstrap leaked remote details")
				}
			case <-time.After(time.Second):
				t.Fatal("bootstrap did not complete")
			}
			select {
			case e := <-events:
				if e.EntityID != op.ID || e.Topic == "" {
					t.Fatal("missing operation identity")
				}
			case <-time.After(time.Second):
				t.Fatal("bootstrap event missing")
			}
		})
	}
}
