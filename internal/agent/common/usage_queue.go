package common

import (
	"context"
	"errors"
	commonproto "laz/generated/nodeproto/agentcommon"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/protocol"
	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	"time"

	"google.golang.org/protobuf/proto"
)

type usageQueue struct {
	identity  Identity
	state     StateStore
	transport transportstore.Store
}

type telemetryBatchStore interface {
	DeferTelemetryRepairs(context.Context, []util.UUID, int64) error
	DeleteTelemetryReports(context.Context, []util.UUID) error
}

func newUsageQueue(identity Identity, state StateStore, transport transportstore.Store) *usageQueue {
	return &usageQueue{identity: identity, state: state, transport: transport}
}
func (q *usageQueue) Observe(ctx context.Context, snapshot agentstore.TrafficSnapshot) error {
	return q.state.ObserveTraffic(ctx, snapshot)
}

// Repair is bounded and uses stable IDs. A crash after either database commit
// merely repeats insertion or delivery, never creates another accounting ID.
func (q *usageQueue) EnsureOutbox(ctx context.Context) error {
	now := time.Now()
	reports, err := q.state.ListTelemetryReports(ctx, now.UnixMilli(), 100)
	if err != nil {
		return err
	}
	var messages []transportstore.Message
	var ids []util.UUID
	for _, r := range reports {
		messages = append(messages, transportstore.Message{
			ID: r.ID, ActorID: q.identity.NodeID, Type: r.Type, Payload: r.Payload, Status: transportstore.StatusPending, AvailableAt: now,
			CreatedAt: time.UnixMilli(r.ObservedMS), ExpirationBase: time.UnixMilli(r.ObservedMS),
		})
		ids = append(ids, r.ID)
	}
	if batch, ok := q.transport.(transportstore.BatchStore); ok {
		if err = batch.EnqueueBatchIfAbsent(ctx, messages); err != nil {
			return err
		}
	} else {
		for _, message := range messages {
			if err = q.transport.EnqueueIfAbsent(ctx, message); err != nil {
				return err
			}
		}
	}
	at := now.Add(time.Minute).UnixMilli()
	if batch, ok := q.state.(telemetryBatchStore); ok {
		return batch.DeferTelemetryRepairs(ctx, ids, at)
	}
	for _, id := range ids {
		if err = q.state.DeferTelemetryRepair(ctx, id, at); err != nil {
			return err
		}
	}
	return nil
}
func (q *usageQueue) List(ctx context.Context, limit int) ([]transportstore.Message, error) {
	if err := q.EnsureOutbox(ctx); err != nil {
		return nil, err
	}
	return q.transport.LeasePending(ctx, q.identity.NodeID, limit, time.Minute, q.expirationPolicy())
}
func (q *usageQueue) Ack(ctx context.Context, id util.UUID, ack *commonproto.UsageAck) error {
	return q.AckBatch(ctx, []telemetryACK{{id: id, ack: ack}})
}

type telemetryACK struct {
	id  util.UUID
	ack *commonproto.UsageAck
}

func (q *usageQueue) AckBatch(ctx context.Context, acknowledgements []telemetryACK) error {
	var ids []util.UUID
	var results []transportstore.Acknowledgement
	for _, item := range acknowledgements {
		id, ack := item.id, item.ack
		if ack == nil || !ack.GetOk() {
			return errors.New("telemetry acknowledgement rejected")
		}
		raw, err := proto.Marshal(ack)
		if err != nil {
			return err
		}
		ids = append(ids, id)
		results = append(results, transportstore.Acknowledgement{ID: id, Result: raw})
	}
	// Source commit must precede the outbox commit. A crash between them retries
	// the existing message with its original ID, never recreating a new report.
	if batch, ok := q.state.(telemetryBatchStore); ok {
		if err := batch.DeleteTelemetryReports(ctx, ids); err != nil {
			return err
		}
	} else {
		for _, id := range ids {
			if err := q.state.DeleteTelemetryReport(ctx, id); err != nil {
				return err
			}
		}
	}
	if batch, ok := q.transport.(transportstore.BatchStore); ok {
		return batch.MarkAckedBatch(ctx, results)
	}
	for _, result := range results {
		if err := q.transport.MarkAcked(ctx, result.ID, result.Result); err != nil {
			return err
		}
	}
	return nil
}
func (q *usageQueue) Fail(ctx context.Context, id util.UUID, cause error) {
	message := ""
	if cause != nil {
		message = cause.Error()
	}
	_ = q.transport.MarkFailed(ctx, id, message, time.Now().Add(time.Minute))
}
func decodeUsageBatch(msg transportstore.Message) (*commonproto.UsageBatch, error) {
	b := &commonproto.UsageBatch{}
	if err := proto.Unmarshal(msg.Payload, b); err != nil {
		return nil, err
	}
	if msg.ActorID.IsZero() || b.NodeId != nil || b.FromMs <= 0 || b.ToMs < b.FromMs || len(b.Records) == 0 || len(b.Records) > 100 {
		return nil, errors.New("invalid stored traffic batch")
	}
	b.NodeId = protocol.ToProtoUUID(msg.ActorID)
	seen := make(map[util.UUID]bool, len(b.Records))
	for _, r := range b.Records {
		id, err := protocol.FromProtoUUID(r.GetConnectionId())
		if err != nil {
			return nil, err
		}
		if r.RxBytes < 0 || r.TxBytes < 0 || seen[id] {
			return nil, errors.New("invalid stored traffic record")
		}
		seen[id] = true
	}
	return b, nil
}

func decodeVPNState(msg transportstore.Message) (*commonproto.VPNState, error) {
	v := &commonproto.VPNState{}
	if err := proto.Unmarshal(msg.Payload, v); err != nil {
		return nil, err
	}
	if msg.ActorID.IsZero() || v.NodeId != nil || v.FromMs <= 0 || v.ToMs <= v.FromMs || v.Status == "" {
		return nil, errors.New("invalid stored VPN interval")
	}
	v.NodeId = protocol.ToProtoUUID(msg.ActorID)
	return v, nil
}

func (q *usageQueue) retention() time.Duration {
	if st, ok := q.state.(interface{ TelemetryRetention() time.Duration }); ok {
		return st.TelemetryRetention()
	}
	return agentstore.TelemetryRetention
}

func (q *usageQueue) expirationPolicy() transportstore.ExpirationPolicy {
	ttl := q.retention()
	return transportstore.ExpirationPolicy{Lifetimes: map[string]time.Duration{"traffic_batch": ttl, "vpn_state": ttl}}
}
func (q *usageQueue) cleanupPolicy() transportstore.CleanupPolicy {
	policy := transportstore.DefaultCleanupPolicy()
	policy.TelemetryRetention = q.retention()
	return policy
}
