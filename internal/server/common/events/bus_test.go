package events

import (
	"context"
	"errors"
	"laz/internal/common/util"
	"testing"

	"laz/internal/server/common/model"
)

type notificationStore struct {
	brokenStore
	event model.Event
}

func (s *notificationStore) DeliverPending(_ context.Context, _ string, _ int, send func(model.Event) error) error {
	return send(s.event)
}
func TestNotificationInvalidationsFanOutAndCoalesce(t *testing.T) {
	s := &notificationStore{event: model.Event{ID: util.New(), Type: "notifications.changed"}}
	b := New(s)
	a, unsubA := b.SubscribeNotifications("one")
	defer unsubA()
	c, unsubC := b.SubscribeNotifications("one")
	defer unsubC()
	other, stop := b.SubscribeNotifications("two")
	defer stop()
	for range 3 {
		s.event.ID = util.New()
		if e := b.Deliver(context.Background(), "one", 1, func(model.Event) error { return nil }); e != nil {
			t.Fatal(e)
		}
	}
	for _, ch := range []<-chan model.Event{a, c} {
		select {
		case e := <-ch:
			if e.ID != s.event.ID {
				t.Fatal("stale invalidation")
			}
		default:
			t.Fatal("missing invalidation")
		}
	}
	select {
	case <-other:
		t.Fatal("cross-admin delivery")
	default:
	}
}

type brokenStore struct{}

func (brokenStore) CreateEvent(model.Event) (model.Event, error) {
	return model.Event{}, errors.New("storage failed")
}
func (brokenStore) DeliverPending(context.Context, string, int, func(model.Event) error) error {
	return errors.New("storage failed")
}
func TestErrorsAreNotEmptySuccess(t *testing.T) {
	b := New(brokenStore{})
	if _, err := b.Publish(context.Background(), model.Event{}); err == nil {
		t.Fatal("publish failure hidden")
	}
	if err := b.Deliver(context.Background(), "test", 1, func(model.Event) error { t.Fatal("called with no event"); return nil }); err == nil {
		t.Fatal("read failure hidden")
	}
}
