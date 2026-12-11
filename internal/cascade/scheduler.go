package cascade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"laz/internal/common/atomicfile"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"time"

	"laz/internal/common/backoff"
	"laz/internal/common/diagnostics"
	contract "laz/internal/common/protocol/cascade"
)

func (r Runtime) statusRoot() string {
	if r.root() != Directory {
		return r.root()
	}
	return GeoStateDirectory
}

func nextGeoUpdate(now time.Time) time.Time {
	now = now.UTC()
	day := time.Date(now.Year(), now.Month(), now.Day(), 2, 0, 0, 0, time.UTC)
	day = day.AddDate(0, 0, (int(time.Saturday)-int(day.Weekday())+7)%7)
	if !day.After(now) {
		day = day.AddDate(0, 0, 7)
	}
	return day
}

// Tick serializes scheduling, download and apply with manual routing changes.
// Only a committed conf.json is refreshed; unfinished input files are never applied.
func (r Runtime) Tick(ctx context.Context, now time.Time) (next time.Time, err error) {
	err = r.locked(ctx, func() error {
		var e error
		next, e = r.tick(ctx, now)
		return e
	})
	return
}

func (r Runtime) tick(ctx context.Context, now time.Time) (next time.Time, err error) {
	now = now.UTC()
	err = func() error {
		state, e := contract.ReadGeoStatus(r.statusRoot())
		if e != nil && !errors.Is(e, os.ErrNotExist) {
			return e
		}
		if e == nil && now.Before(state.Next) {
			next = state.Next
			return nil
		}
		if errors.Is(e, os.ErrNotExist) {
			state.Next = nextGeoUpdate(now)
			if info, statErr := os.Stat(filepath.Join(r.root(), "conf.json")); statErr == nil {
				state.Next = nextGeoUpdate(info.ModTime())
			}
			if now.Before(state.Next) {
				next = state.Next
				return r.saveGeoStatus(state)
			}
		}
		attempt, cancel := context.WithTimeout(ctx, 5*time.Minute)
		updateErr := r.refreshGeo(attempt)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		state.Checked = now
		if updateErr != nil {
			state.Failures = min(state.Failures+1, 100)
			delay := time.Hour
			if state.Failures > 1 {
				backoff := backoff.New(time.Hour, 24*time.Hour)
				for i := 1; i < state.Failures; i++ {
					delay = backoff.Next()
				}
			}
			state.Next = now.Add(delay)
			state.Error = diagnostics.Text(updateErr.Error())
		} else {
			state.Failures = 0
			state.Error = ""
			state.Next = nextGeoUpdate(now)
		}
		next = state.Next
		return errors.Join(updateErr, r.saveGeoStatus(state))
	}()
	return
}

func (r Runtime) saveGeoStatus(state GeoStatus) error {
	raw, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(r.statusRoot(), 0755); err != nil {
		return err
	}
	return atomicfile.Write(filepath.Join(r.statusRoot(), GeoStateFile), raw, 0644)
}

func (r Runtime) refreshGeo(ctx context.Context) error {
	current, _, err := loadSnapshot(filepath.Join(r.root(), "conf.json"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if current.GeoIP == "" {
		return nil
	}
	// Verify participant files still describe the committed routing. A failed
	// operation can leave candidate inputs; only the operation may apply them.
	base, err := r.geoSnapshot(ctx, nil)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(base, current) {
		return errors.New("GeoIP update waits for unfinished cascade configuration changes")
	}
	db, err := r.downloadGeo(ctx)
	if err != nil {
		return err
	}
	candidate, err := r.geoSnapshot(ctx, db)
	if err != nil {
		return err
	}
	if reflect.DeepEqual(candidate, current) {
		return nil
	}
	path, err := r.writeCandidate(candidate)
	if err != nil {
		return err
	}
	defer os.Remove(path)
	if reflect.DeepEqual(candidate.Sources, current.Sources) && candidate.IPv6 == current.IPv6 {
		raw, err := readFile(path)
		if err != nil {
			return err
		}
		return atomicfile.WritePrivate(filepath.Join(r.root(), "conf.json"), raw)
	}
	if r.root() == Directory {
		if err = r.run(ctx, "set -eu\n"+checkNoTransitionGuard); err != nil {
			return err
		}
	}
	return r.apply(ctx, path)
}

// Refresh exits after reconciling the persistent state and the systemd timer.
// Ordinary update failures use the saved backoff; infrastructure failures let
// systemd restart this command to repair an interrupted scheduling operation.
func (r Runtime) Refresh(ctx context.Context) error {
	return r.refreshScheduled(ctx, time.Now(), func(next time.Time) error {
		if err := atomicfile.Write("/etc/systemd/system/lazgate-cascade-utils.timer", []byte(geoTimer(next)), 0644); err != nil {
			return err
		}
		return r.run(ctx, "systemctl daemon-reload\nsystemctl enable lazgate-cascade-utils.timer\nsystemctl --no-block restart lazgate-cascade-utils.timer\n")
	})
}

func (r Runtime) refreshScheduled(ctx context.Context, now time.Time, schedule func(time.Time) error) error {
	return r.locked(ctx, func() error {
		if _, err := os.Stat(filepath.Join(r.root(), "conf.json")); err != nil {
			return err
		}
		next, updateErr := r.tick(ctx, now)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		state, err := contract.ReadGeoStatus(r.statusRoot())
		if err != nil || next.IsZero() || !state.Next.Equal(next) || !next.After(now) {
			return errors.Join(updateErr, err, errors.New("cascade update schedule was not persisted"))
		}
		if updateErr != nil {
			slog.Error("cascade GeoIP update failed", "error", diagnostics.Text(updateErr.Error()), "next", next)
		}
		return schedule(next)
	})
}

func geoTimer(next time.Time) string {
	return fmt.Sprintf(`[Unit]
Description=LazGate cascade country database update schedule
[Timer]
OnCalendar=%s UTC
AccuracySec=1s
Persistent=true
Unit=lazgate-cascade-utils.service
[Install]
WantedBy=timers.target
`, next.UTC().Format("2006-01-02 15:04:05"))
}
