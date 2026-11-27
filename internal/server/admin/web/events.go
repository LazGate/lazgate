package web

import (
	"log/slog"
	"net/http"

	adminauthsvc "laz/internal/server/admin"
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
	principal, ok := adminauthsvc.PrincipalFromContext(r.Context())
	if !ok || principal.IdentityID.IsZero() {
		http.Error(w, "unauthorized", 401)
		return
	}
	topic := eventsvc.AdminTopic(principal.IdentityID)
	sessionID := principal.SessionID
	if err := httpx.StreamEvents(w, r, a.events, topic, httpx.SessionPresence(a.store, sessionID), httpx.EventStreamSession{Registry: a.store.SessionStreams(), Info: principal.StreamInfo, TokenHash: principal.StreamTokenHash}); err != nil && !httpx.IsStreamClosed(err) {
		slog.Warn("event stream stopped", "topic", topic, "error", err)
	}
}
