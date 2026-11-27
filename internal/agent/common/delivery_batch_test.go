package common

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	commonproto "laz/generated/nodeproto/agentcommon"
	hy "laz/generated/nodeproto/hysteria"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/queue"
	"laz/internal/common/util"
)

type interruptedBatchClient struct {
	processorTestClient
	calls int
}

func (c *interruptedBatchClient) SendVPNState(context.Context, util.UUID, *commonproto.VPNState) (*commonproto.UsageAck, error) {
	c.calls++
	if c.calls == 3 {
		return nil, errors.New("connection lost")
	}
	return &commonproto.UsageAck{Ok: true}, nil
}

func TestDeliveryBatchPersistsSuccessBeforeSendFailure(t *testing.T) {
	ctx := context.Background()
	st, err := agentstore.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	queuePath := filepath.Join(t.TempDir(), "outbox.db")
	tr, err := queue.OpenSQLite(queuePath)
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	node := util.New()
	raw, err := proto.Marshal(&commonproto.VPNState{FromMs: 1, ToMs: 2, Status: "active"})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 10; i++ {
		if err := tr.Enqueue(ctx, queue.Message{ID: util.New(), ActorID: node, Type: "vpn_state", Payload: raw, AvailableAt: time.Now(), ExpirationBase: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	messages, err := tr.LeasePending(ctx, node, 10, time.Minute, queue.ExpirationPolicy{DefaultLifetime: time.Hour})
	if err != nil || len(messages) != 10 {
		t.Fatalf("lease=%d err=%v", len(messages), err)
	}
	p := NewProcessor[*hy.EditServerConfig, *hy.ServerMessage](ProcessorConfig{Identity: Identity{NodeID: node}}, &interruptedBatchClient{}, nil, st, tr)
	if err := p.deliverBatch(ctx, messages); err == nil {
		t.Fatal("missing send error")
	}
	db, err := sql.Open("sqlite", queuePath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for i, message := range messages {
		var status queue.Status
		if err := db.QueryRowContext(ctx, "select status from transport_outbox_messages where id=?", message.ID.Bytes()).Scan(&status); err != nil {
			t.Fatal(err)
		}
		want := queue.StatusPending
		if i < 2 {
			want = queue.StatusAcked
		}
		if status != want {
			t.Fatalf("message %d status=%v want=%v", i, status, want)
		}
	}
}

func TestSyncDoesNotCollectTelemetry(t *testing.T) {
	p := NewProcessor[*hy.EditServerConfig, *hy.ServerMessage](ProcessorConfig{
		ReadInvocation: func(context.Context, string) (string, error) { t.Fatal("sync collected telemetry"); return "", nil },
	}, &processorTestClient{}, &processorTestDelegate{}, processorTestState{}, queue.NopStore{})
	for _, trigger := range []SyncTrigger{SyncConnected, SyncPeriodic, SyncRefresh} {
		if _, err := p.syncCredentials(context.Background(), SyncRequest{Trigger: trigger}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestACKWriterFlushesWhileNextResponseStalls(t *testing.T) {
	input := make(chan telemetryACK, 10)
	saved := make(chan int, 3)
	done := make(chan error, 1)
	go func() {
		done <- persistTelemetryACKs(context.Background(), input, 20*time.Millisecond, func(_ context.Context, batch []telemetryACK) error { saved <- len(batch); return nil })
	}()
	input <- telemetryACK{}
	select {
	case n := <-saved:
		if n != 1 {
			t.Fatalf("saved %d", n)
		}
	case <-time.After(time.Second):
		t.Fatal("ACK waits for next response")
	}
	for i := 0; i < 10; i++ {
		input <- telemetryACK{}
	}
	select {
	case n := <-saved:
		if n != 10 {
			t.Fatalf("saved %d", n)
		}
	case <-time.After(time.Second):
		t.Fatal("full batch not flushed")
	}
	input <- telemetryACK{}
	close(input)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := <-saved; n != 1 {
		t.Fatalf("tail=%d", n)
	}
}

type batchTestState struct {
	processorTestState
	order *[]string
	fail  error
}

func (s batchTestState) DeferTelemetryRepairs(context.Context, []util.UUID, int64) error {
	return nil
}
func (s batchTestState) DeleteTelemetryReports(_ context.Context, ids []util.UUID) error {
	*s.order = append(*s.order, "source")
	if len(ids) != 2 {
		panic("expected two ACKs")
	}
	return s.fail
}

type batchTestQueue struct {
	queue.NopStore
	order *[]string
	fail  error
}

func (s batchTestQueue) EnqueueBatchIfAbsent(context.Context, []queue.Message) error { return nil }
func (s batchTestQueue) MarkAckedBatch(_ context.Context, acks []queue.Acknowledgement) error {
	*s.order = append(*s.order, "outbox")
	if len(acks) != 2 {
		panic("expected two ACKs")
	}
	return s.fail
}
func TestACKBatchCommitOrderAndFailure(t *testing.T) {
	for _, failure := range []string{"", "source", "outbox", "rejected"} {
		t.Run(failure, func(t *testing.T) {
			var order []string
			state := batchTestState{order: &order}
			transport := batchTestQueue{order: &order}
			if failure == "source" {
				state.fail = errors.New("source failed")
			}
			if failure == "outbox" {
				transport.fail = errors.New("outbox failed")
			}
			acks := []telemetryACK{{util.New(), &commonproto.UsageAck{Ok: true}}, {util.New(), &commonproto.UsageAck{Ok: failure != "rejected"}}}
			q := newUsageQueue(Identity{}, state, transport)
			err := q.AckBatch(context.Background(), acks)
			if (err != nil) != (failure != "") {
				t.Fatalf("err=%v", err)
			}
			want := []string{"source", "outbox"}
			if failure == "source" {
				want = want[:1]
			}
			if failure == "rejected" {
				want = nil
			}
			if !reflect.DeepEqual(order, want) {
				t.Fatalf("order %v want %v", order, want)
			}
		})
	}
}

func TestACKWriterPropagatesStorageError(t *testing.T) {
	input := make(chan telemetryACK, 1)
	input <- telemetryACK{}
	close(input)
	want := errors.New("commit failed")
	if err := persistTelemetryACKs(context.Background(), input, time.Second, func(context.Context, []telemetryACK) error { return want }); !errors.Is(err, want) {
		t.Fatal(err)
	}
}
