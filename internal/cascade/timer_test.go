package cascade

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	contract "laz/internal/common/protocol/cascade"
)

func TestRefreshRepairsInterruptedTimerWithoutDownloadingAgain(t *testing.T) {
	r, now := dueFixture(t)
	requests := 0
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests++
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer s.Close()
	r.GeoURL = s.URL
	broken := errors.New("systemctl unavailable")
	err := r.refreshScheduled(context.Background(), now, func(time.Time) error { return broken })
	if !errors.Is(err, broken) || requests != 1 {
		t.Fatalf("first run: %v, requests=%d", err, requests)
	}
	state, err := contract.ReadGeoStatus(r.statusRoot())
	if err != nil || state.Failures != 1 || !state.Next.Equal(now.Add(time.Hour)) {
		t.Fatalf("saved retry: %+v, %v", state, err)
	}
	var scheduled time.Time
	err = r.refreshScheduled(context.Background(), now.Add(time.Minute), func(next time.Time) error {
		scheduled = next
		return nil
	})
	if err != nil || requests != 1 || !scheduled.Equal(state.Next) {
		t.Fatalf("repair: %v, requests=%d, next=%s", err, requests, scheduled)
	}
}

func TestRefreshSuccessSchedulesNextWeek(t *testing.T) {
	r, now := dueFixture(t)
	var scheduled time.Time
	if err := r.refreshScheduled(context.Background(), now, func(next time.Time) error {
		scheduled = next
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !scheduled.Equal(nextGeoUpdate(now)) {
		t.Fatal(scheduled)
	}
	timer := geoTimer(scheduled)
	for _, want := range []string{"OnCalendar=2026-12-05 02:00:00 UTC", "Persistent=true", "AccuracySec=1s", "Unit=lazgate-cascade-utils.service"} {
		if !strings.Contains(timer, want) {
			t.Fatalf("missing %q in %s", want, timer)
		}
	}
}

func TestRefreshDoesNotScheduleUnpersistedState(t *testing.T) {
	r, now := dueFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	called := false
	err := r.refreshScheduled(ctx, now, func(time.Time) error { called = true; return nil })
	if err == nil || called {
		t.Fatalf("err=%v scheduled=%v", err, called)
	}
}
