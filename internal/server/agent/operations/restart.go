package operations

import (
	"context"
	"encoding/json"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/events"
	"laz/internal/server/common/model"
)

const RestartVPN = "node.restart"

type RestartPayload struct {
	ID        util.UUID
	NodeID    util.UUID
	Initiator util.UUID
	Command   string
	NodeType  model.NodeType
	Deadline  time.Time
}

func (p RestartPayload) Message() queue.Message {
	if p.Deadline.IsZero() {
		p.Deadline = time.Now().UTC().Add(RestartLifetime)
	}
	raw, _ := json.Marshal(p)
	return queue.Message{ID: p.ID, ActorID: queue.ServerActorID, Type: RestartVPN, Payload: raw, ExpirationBase: p.Deadline.Add(-RestartLifetime)}
}

type RestartHandler func(context.Context, RestartPayload) (string, error)

func (h RestartHandler) Handle(ctx context.Context, msg queue.Message) (Result, error) {
	var p RestartPayload
	if err := json.Unmarshal(msg.Payload, &p); err != nil {
		return Result{Status: queue.StatusFailed, PublicReason: "Не удалось прочитать команду перезапуска"}, nil
	}
	var reason string
	if time.Now().Before(p.Deadline) {
		ctx, cancel := context.WithDeadline(ctx, p.Deadline)
		reasonText, err := h(ctx, p)
		cancel()
		if err != nil {
			return Result{RetryAt: time.Now().Add(2 * time.Second)}, err
		}
		reason = reasonText
	} else {
		reason = "Агент не подтвердил перезапуск до истечения времени ожидания"
	}
	result := Result{Status: queue.StatusApplied, PublicReason: reason}
	if reason != "" {
		result.Status = queue.StatusFailed
	}
	result.Events = []model.Event{{
		Topic: events.AdminTopic(p.Initiator), Type: "node.restart.changed", EntityType: "node", EntityID: p.NodeID,
		PayloadJSON: MustJSON(map[string]any{"operation_id": p.ID, "step_type": RestartVPN, "status": string(result.Status)}),
	}}
	return result, nil
}
