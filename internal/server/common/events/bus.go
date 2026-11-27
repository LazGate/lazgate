package events

import (
	"context"
	"errors"
	"sync"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

const (
	AdminTopicPrefix  = "admin:"
	ClientTopicPrefix = "client:"
)

type Store interface {
	CreateEvent(model.Event) (model.Event, error)
	DeliverPending(context.Context, string, int, func(model.Event) error) error
}

type Bus struct {
	store   Store
	mu      sync.Mutex
	changes map[string]map[chan model.Event]struct{}
}

// Notification invalidations reach every live session, while durable event
// delivery and initiator-only toasts keep their existing single-consumer semantics.
func (b *Bus) SubscribeNotifications(topic string) (<-chan model.Event, func()) {
	ch := make(chan model.Event, 1)
	b.mu.Lock()
	if b.changes == nil {
		b.changes = map[string]map[chan model.Event]struct{}{}
	}
	if b.changes[topic] == nil {
		b.changes[topic] = map[chan model.Event]struct{}{}
	}
	b.changes[topic][ch] = struct{}{}
	b.mu.Unlock()
	return ch, func() {
		b.mu.Lock()
		delete(b.changes[topic], ch)
		if len(b.changes[topic]) == 0 {
			delete(b.changes, topic)
		}
		b.mu.Unlock()
	}
}

func New(store Store) *Bus {
	return &Bus{store: store}
}

func AdminTopic(principal util.UUID) string {
	return AdminTopicPrefix + principal.String()
}

func ClientTopic(userID util.UUID) string {
	return ClientTopicPrefix + userID.String()
}

func (b *Bus) Publish(ctx context.Context, event model.Event) (model.Event, error) {
	if b == nil || b.store == nil {
		return event, errors.New("event storage unavailable")
	}
	if event.Status == "" {
		event.Status = model.EventPending
	}
	if event.PayloadJSON == "" {
		event.PayloadJSON = "{}"
	}
	if event.CreatedAtMS == 0 {
		event.CreatedAtMS = time.Now().UTC().UnixMilli()
	}
	if event.ExpiresAtMS == 0 {
		event.ExpiresAtMS = time.Now().UTC().Add(10 * time.Minute).UnixMilli()
	}
	if err := ctx.Err(); err != nil {
		return event, err
	}
	return b.store.CreateEvent(event)
}

func (b *Bus) Deliver(ctx context.Context, topic string, limit int, send func(model.Event) error) error {
	if b == nil || b.store == nil {
		return errors.New("event storage unavailable")
	}
	var changed *model.Event
	err := b.store.DeliverPending(ctx, topic, limit, func(e model.Event) error {
		if err := send(e); err != nil {
			return err
		}
		if e.Type == "notifications.changed" {
			copy := e
			changed = &copy
		}
		return nil
	})
	if changed != nil {
		b.mu.Lock()
		for ch := range b.changes[topic] {
			select {
			case ch <- *changed:
			default:
				select {
				case <-ch:
				default:
				}
				select {
				case ch <- *changed:
				default:
				}
			}
		}
		b.mu.Unlock()
	}
	return err
}
