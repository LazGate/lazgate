package web

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"laz/internal/server/common/model"
	"laz/internal/server/common/storageerrors"
	httpx "laz/internal/server/common/web"
)

func (a *App) sessionTraffic(w http.ResponseWriter, r *http.Request) {
	auth, ok := a.authenticateStrong(w, r, false)
	if !ok {
		return
	}
	q := r.URL.Query()
	period, valid := map[string]struct{ duration, width time.Duration }{
		"1h":  {time.Hour, time.Minute},
		"24h": {24 * time.Hour, time.Hour},
		"7d":  {7 * 24 * time.Hour, time.Hour},
		"30d": {30 * 24 * time.Hour, 24 * time.Hour},
	}[q.Get("range")]
	if !valid {
		httpx.Error(w, 400, "invalid traffic period")
		return
	}
	now := time.Now().UnixMilli()
	to := now
	if q.Has("to_ms") {
		v, err := strconv.ParseInt(q.Get("to_ms"), 10, 64)
		if err != nil || v < period.duration.Milliseconds() || v > now {
			httpx.Error(w, 400, "invalid traffic period")
			return
		}
		to = v
	}
	settings, err := a.store.GetApplicationSettings()
	if errors.Is(err, storageerrors.ErrNotFound) {
		settings = model.ApplicationSettings{}
	} else if err != nil {
		httpx.StoreError(w, err)
		return
	}
	settings = settings.WithTelemetryDefaults()
	cutoff := now - int64(settings.TrafficRetentionDays)*86400000
	if to <= cutoff {
		httpx.Error(w, 400, "invalid traffic period")
		return
	}
	requestedFrom := to - period.duration.Milliseconds()
	from := max(cutoff, requestedFrom)
	width := period.width.Milliseconds()
	detailCutoff := now - int64(settings.TelemetryRetentionDays)*86400000
	if from < detailCutoff {
		width = max(width, (5 * time.Minute).Milliseconds())
	}
	points, err := a.store.ClientTraffic(r.Context(), auth.User.ID, from, to, width)
	if err != nil {
		httpx.StoreError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, map[string]any{"from_ms": from, "to_ms": to, "width_ms": width, "points": points, "cutoff_ms": cutoff, "detail_cutoff_ms": detailCutoff, "partial": requestedFrom < cutoff})
}
