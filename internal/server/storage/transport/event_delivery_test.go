package transport

import (
	"context"

	"laz/internal/server/common/model"
)

func collectDeliveredEvents(s *Store, topic string, limit int) ([]model.Event, error) {
	var events []model.Event
	err := s.DeliverPending(context.Background(), topic, limit, func(event model.Event) error {
		events = append(events, event)
		return nil
	})
	return events, err
}
