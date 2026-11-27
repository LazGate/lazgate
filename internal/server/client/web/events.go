package web

import (
	"log/slog"
	"net/http"

	clientsvc "laz/internal/server/client"
	eventsvc "laz/internal/server/common/events"
	httpx "laz/internal/server/common/web"
)

func (a *App) eventsStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(405)
		return
	}
	if a.events == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	auth, ok := a.eventAuthContext(w, r)
	if !ok {
		return
	}
	topic := eventsvc.ClientTopic(auth.User.ID)
	sessionID := auth.Session.ID
	if err := httpx.StreamEvents(w, r, a.events, topic, httpx.SessionPresence(a.store, sessionID), httpx.EventStreamSession{Registry: a.store.SessionStreams(), Info: auth.StreamInfo, TokenHash: auth.Session.TokenHash}); err != nil && !httpx.IsStreamClosed(err) {
		slog.Warn("event stream stopped", "topic", topic, "error", err)
	}
}
func (a *App) eventAuthContext(w http.ResponseWriter, r *http.Request) (clientsvc.StrongAuthContext, bool) {
	return a.authenticateStrong(w, r, false)
}
