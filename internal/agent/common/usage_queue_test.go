package common

import (
	"bytes"
	"context"
	"errors"
	commonproto "laz/generated/nodeproto/agentcommon"
	agentstore "laz/internal/agent/store"
	protocol "laz/internal/common/protocol"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"
)

type failAckStore struct{ queue.Store }

func (failAckStore) MarkAcked(context.Context, util.UUID, []byte) error { return errors.New("crash") }
func TestIntervalOutboxRecoveryAndACKBoundary(t *testing.T) {
	ctx := context.Background()
	st, err := agentstore.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tr, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	now := time.Now().UnixMilli()
	if err = st.ObserveTraffic(ctx, agentstore.TrafficSnapshot{CollectedMS: now, InvocationID: "11111111111141118111111111111111", Records: []agentstore.UsageRecord{{ConnectionID: util.MustParse("63000000-0000-0000-0000-000000000000"), RXBytes: 10}}}); err != nil {
		t.Fatal(err)
	}
	reports, err := st.ListTelemetryReports(ctx, now, 100)
	if err != nil || len(reports) != 1 {
		t.Fatalf("%v %v", reports, err)
	}
	q := newUsageQueue(Identity{NodeID: util.MustParse("6e000000-0000-0000-0000-000000000000")}, st, tr)
	msgs, err := q.List(ctx, 1)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("%v %v", msgs, err)
	}
	msg := msgs[0]
	if msg.ID != reports[0].ID {
		t.Fatal("unstable ID")
	}
	if !bytes.Equal(msg.Payload, reports[0].Payload) {
		t.Fatal("outbox changed immutable protobuf payload")
	}
	b, err := decodeUsageBatch(msg)
	if err != nil || b.Records[0].RxBytes != 10 || b.FromMs != now {
		t.Fatalf("%+v %v", b, err)
	}
	if err = tr.MarkFailed(ctx, msg.ID, "lost ack", time.Now()); err != nil {
		t.Fatal(err)
	}
	msgs, err = q.List(ctx, 1)
	if err != nil || len(msgs) != 1 || msgs[0].ID != msg.ID {
		t.Fatalf("%v %v", msgs, err)
	}
	q.transport = failAckStore{tr}
	if err = q.Ack(ctx, msg.ID, &commonproto.UsageAck{Ok: true}); err == nil {
		t.Fatal("expected injected crash")
	}
	reports, _ = st.ListTelemetryReports(ctx, now+60001, 100)
	if len(reports) != 0 {
		t.Fatal("source not deleted")
	}
	q.transport = tr
	if err = q.Ack(ctx, msg.ID, &commonproto.UsageAck{Ok: true}); err != nil {
		t.Fatal(err)
	}
	var saved []byte
	if err = tr.DB().QueryRowContext(ctx, "select result from transport_outbox_messages where id=?", msg.ID.Bytes()).Scan(&saved); err != nil {
		t.Fatal(err)
	}
	var savedACK commonproto.UsageAck
	if err = proto.Unmarshal(saved, &savedACK); err != nil || !savedACK.Ok {
		t.Fatalf("stored protobuf ACK: %v %v", &savedACK, err)
	}
	state, _ := st.GetConnectionTrafficState(ctx, util.MustParse("63000000-0000-0000-0000-000000000000"))
	if state.ObservedRXBytes != 10 {
		t.Fatal("ACK changed baseline")
	}
	for _, total := range []int64{1000, 500} {
		if err = q.Ack(ctx, msg.ID, &commonproto.UsageAck{Ok: true, Records: []*commonproto.AcknowledgedUsage{{ConnectionId: protocol.ToProtoUUID(util.MustParse("63000000-0000-0000-0000-000000000000")), RxBytes: total}}}); err != nil {
			t.Fatal(err)
		}
		state, _ = st.GetConnectionTrafficState(ctx, util.MustParse("63000000-0000-0000-0000-000000000000"))
		if state.ObservedRXBytes != 10 {
			t.Fatal("repeated totals changed observed baseline")
		}
	}
}
func TestExpiredReportsNotRecreated(t *testing.T) {
	ctx := context.Background()
	st, err := agentstore.Open(filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	tr, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "outbox.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer tr.Close()
	now := time.Now().UnixMilli()
	for _, s := range []agentstore.TrafficSnapshot{
		{CollectedMS: now - agentstore.TelemetryRetention.Milliseconds() - 1, InvocationID: "11111111111141118111111111111111", Records: []agentstore.UsageRecord{{ConnectionID: util.MustParse("63000000-0000-0000-0000-000000000000"), RXBytes: 100}}},
		{CollectedMS: now, InvocationID: "11111111111141118111111111111111", Records: []agentstore.UsageRecord{{ConnectionID: util.MustParse("63000000-0000-0000-0000-000000000000"), RXBytes: 125}}},
	} {
		if err = st.ObserveTraffic(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	q := newUsageQueue(Identity{NodeID: util.MustParse("6e000000-0000-0000-0000-000000000000")}, st, tr)
	msgs, err := q.List(ctx, 100)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("%v %v", msgs, err)
	}
	b, _ := decodeUsageBatch(msgs[0])
	if b.Records[0].RxBytes != 25 {
		t.Fatal("expired bytes counted twice")
	}
	if msgs[0].Deadline.UnixMilli() != now+agentstore.TelemetryRetention.Milliseconds() {
		t.Fatal("wrong expiry")
	}
	if err = st.CleanupTelemetry(ctx, now); err != nil {
		t.Fatal(err)
	}
}
