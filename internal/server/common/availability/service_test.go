package availability

import (
	"context"
	"encoding/json"
	"errors"
	"laz/internal/server/common/model"
	"laz/internal/server/common/problems"
	"testing"
	"time"
)

type journal struct {
	problems.Store
	outages    int
	recoveries int
}

func (j *journal) ReportProblem(_ context.Context, o problems.Observation) error {
	if o.Kind == problems.Availability {
		j.outages++
		if !o.Condition {
			panic("availability must be a continuous condition")
		}
	}
	return nil
}
func (j *journal) ResolveProblem(_ context.Context, _ string, resolution string) error {
	if resolution == "availability_restored" {
		j.recoveries++
	}
	return nil
}

func TestUnknownDoesNotResolveOutage(t *testing.T) {
	ctx := context.Background()
	st := &memoryStore{}
	cfg := &settings{model.ApplicationSettings{MonitoringCountries: []string{"NL"}, MonitoringIntervalMinutes: 30}}
	p := &provider{status: Unavailable}
	j := &journal{}
	s := New(st, cfg, p, j, "https://example.org")
	for _, state := range []Status{Unavailable, Unknown, Available} {
		d, _ := st.LoadAvailability(ctx)
		d.ScheduledMS = 0
		st.SaveAvailability(ctx, d)
		p.status = state
		s.check(ctx)
		if state == Unknown && j.recoveries != 0 {
			t.Fatal("provider failure resolved outage")
		}
	}
	if j.outages != 1 || j.recoveries != 1 {
		t.Fatal(j.outages, j.recoveries)
	}
}

type memoryStore struct{ raw []byte }

func (s *memoryStore) LoadAvailability(context.Context) (d Document, e error) {
	if len(s.raw) > 0 {
		e = json.Unmarshal(s.raw, &d)
	}
	return
}
func (s *memoryStore) SaveAvailability(_ context.Context, d Document) error {
	s.raw, _ = json.Marshal(d)
	return nil
}

type settings struct{ model.ApplicationSettings }

func (s *settings) Get() (model.ApplicationSettings, error) { return s.ApplicationSettings, nil }

type provider struct {
	calls  int
	status Status
}

func (p *provider) Countries(context.Context) ([]string, error) { return []string{"NL"}, nil }
func (p *provider) Measure(_ context.Context, _ string, c []string) (map[string]Period, error) {
	p.calls++
	m := map[string]Period{}
	for _, v := range c {
		m[v] = Period{Status: p.status}
	}
	return m, nil
}

func TestRecordKeepsTwoDistinctStates(t *testing.T) {
	c := Country{Code: "NL"}
	for i, s := range []Status{Available, Available, Unavailable, Unavailable, Partial} {
		Record(&c, Period{Status: s}, time.Unix(int64(i+1), 0))
	}
	if c.Current.Status != Partial || c.Current.FirstMS != 5000 || c.Previous.Status != Unavailable || c.Previous.FirstMS != 3000 || c.Previous.LastMS != 4000 {
		t.Fatalf("%+v %+v", c.Current, c.Previous)
	}
}
func TestValidationAndPublicOrigin(t *testing.T) {
	for _, v := range []struct {
		c []string
		n int
	}{{[]string{"NL", "NL"}, 30}, {[]string{"nl"}, 30}, {[]string{"XX"}, 30}, {[]string{"NL"}, 29}, {[]string{"NL", "DE", "FR", "US", "CN", "AE"}, 30}} {
		if Validate(v.c, v.n) == nil {
			t.Fatal(v)
		}
	}
	if Validate([]string{"NL", "DE", "FR", "CN", "AE"}, 30) != nil {
		t.Fatal("valid countries")
	}
	for _, raw := range []string{"http://example.org", "https://localhost", "https://10.0.0.1", "https://user:secret@example.org"} {
		if _, e := Target(raw); e == nil {
			t.Fatal(raw)
		}
	}
	got, e := Target("https://example.org:8443/private-admin?token=secret#x")
	if e != nil || got != "https://example.org:8443/" {
		t.Fatal(got, e)
	}
}
func TestScheduleManualCooldownAndRestart(t *testing.T) {
	ctx := context.Background()
	st := &memoryStore{}
	cfg := &settings{model.ApplicationSettings{MonitoringCountries: []string{"NL"}, MonitoringIntervalMinutes: 30}}
	p := &provider{status: Available}
	s := New(st, cfg, p, nil, "https://example.org/admin")
	s.check(ctx)
	s.check(ctx)
	if p.calls != 1 {
		t.Fatal(p.calls)
	}
	initial, _ := s.Snapshot(ctx)
	p.status = Unavailable
	if e := s.Trigger(ctx); e != nil {
		t.Fatal(e)
	}
	if e := s.Trigger(ctx); !errors.Is(e, ErrBusy) {
		t.Fatal(e)
	}
	s.check(ctx)
	got, _ := s.Snapshot(ctx)
	if got.NextMS != initial.NextMS || got.Countries[0].Previous.Status != Available || got.Countries[0].Current.Status != Unavailable {
		t.Fatalf("%+v", got)
	}
	restored := New(st, cfg, p, nil, "https://example.org/admin")
	if e := restored.Trigger(ctx); !errors.Is(e, ErrCooldown) {
		t.Fatal(e)
	}
	cfg.MonitoringCountries = nil
	s.check(ctx)
	if p.calls != 2 {
		t.Fatal(p.calls)
	}
	if e := s.Trigger(ctx); !errors.Is(e, ErrDisabled) {
		t.Fatal(e)
	}
}
