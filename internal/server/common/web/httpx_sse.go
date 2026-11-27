package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/common/digest"
	"laz/internal/common/util"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"laz/internal/server/common/events"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
)

var ErrStreamClosed = sessionstreams.ErrClosed

type EventStreamSession struct {
	Registry  *sessionstreams.Registry
	Info      *sessionstreams.SessionInfo
	TokenHash digest.SHA256
}

func StreamEvents(w http.ResponseWriter, r *http.Request, bus *events.Bus, topic string, presence func(), options EventStreamSession) error {
	if _, ok := w.(http.Flusher); !ok {
		return errors.New("response streaming unavailable")
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	control := http.NewResponseController(w)
	if options.Registry == nil {
		return ErrStreamClosed
	}
	// Clearing the deadline is last: Close can interrupt a currently blocked write.
	defer control.SetWriteDeadline(time.Time{})
	stream, err := options.Registry.Register(r.Context(), options.Info, options.TokenHash, func() error {
		err := control.SetWriteDeadline(time.Now())
		if errors.Is(err, http.ErrNotSupported) {
			return nil
		}
		return err
	})
	if err != nil {
		return err
	}
	defer stream.Close()

	write := func(raw string) error {
		if err := stream.Check(); err != nil {
			return err
		}
		if err := control.SetWriteDeadline(time.Now().Add(5 * time.Second)); err != nil && !errors.Is(err, http.ErrNotSupported) {
			return err
		}
		if err := stream.Check(); err != nil {
			return err
		}
		if _, err := fmt.Fprint(w, raw); err != nil {
			return err
		}
		if err := stream.Check(); err != nil {
			return err
		}
		return control.Flush()
	}
	if err := write(": connected\n\n"); err != nil {
		return err
	}
	if err := stream.Check(); err != nil {
		return err
	}
	presence()
	tick := time.NewTicker(800 * time.Millisecond)
	defer tick.Stop()
	heartbeat := time.NewTicker(25 * time.Second)
	defer heartbeat.Stop()
	changes, unsubscribe := bus.SubscribeNotifications(topic)
	defer unsubscribe()
	for {
		select {
		case event := <-changes:
			raw, err := json.Marshal(map[string]any{"id": event.ID, "type": event.Type})
			if err != nil {
				return err
			}
			if err = write(fmt.Sprintf("event: notifications.changed\ndata: %s\n\n", raw)); err != nil {
				return err
			}
		case <-stream.Context().Done():
			return stream.Check()
		case <-heartbeat.C:
			if err := stream.Check(); err != nil {
				return err
			}
			presence()
			if err := write(": ping\n\n"); err != nil {
				return err
			}
		case <-tick.C:
			if err := stream.Check(); err != nil {
				return err
			}
			err := bus.Deliver(stream.Context(), topic, 50, func(event model.Event) error {
				if err := stream.Check(); err != nil {
					return err
				}
				var payload any
				if err := json.Unmarshal([]byte(event.PayloadJSON), &payload); err != nil {
					return errors.New("invalid event payload")
				}
				raw, err := json.Marshal(map[string]any{"id": event.ID, "type": event.Type, "entity_type": event.EntityType, "entity_id": event.EntityID, "message": event.Message, "payload": payload, "created_at_ms": event.CreatedAtMS})
				if err != nil {
					return err
				}
				return write(fmt.Sprintf("id: %s\nevent: %s\ndata: %s\n\n", safeEventField(event.ID.String()), safeEventField(event.Type), raw))
			})
			if err != nil {
				return err
			}
		}
	}
}
func safeEventField(value string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == 0 {
			return -1
		}
		return r
	}, value)
}
func IsStreamClosed(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, ErrStreamClosed)
}

// SessionPresence is shared by all transports using the session presence fields.
func SessionPresence(store interface {
	UpdateAuthSessionPresence(util.UUID, time.Time, time.Time) (model.AuthSession, error)
}, sessionID util.UUID) func() {
	return func() {
		if store == nil || sessionID.IsZero() {
			return
		}
		now := time.Now().UTC()
		if _, err := store.UpdateAuthSessionPresence(sessionID, now, now.Add(2*time.Minute)); err != nil {
			slog.Warn("update session presence failed", "error", err)
		}
	}
}
