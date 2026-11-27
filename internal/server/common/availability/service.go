package availability

import (
	"context"
	"errors"
	"laz/internal/server/common/model"
	"laz/internal/server/common/problems"
	"laz/internal/server/common/tasks"
	"sync"
	"time"
)

var ErrBusy = errors.New("Проверка уже выполняется")
var ErrDisabled = errors.New("Выберите страны в настройках мониторинга")
var ErrCooldown = errors.New("Ручная проверка доступна не чаще раза в 15 минут")

type Settings interface {
	Get() (model.ApplicationSettings, error)
}
type Service struct {
	mu        sync.Mutex
	store     Store
	settings  Settings
	provider  Provider
	journal   problems.Store
	target    string
	running   bool
	requested bool
	wake      chan struct{}
}

func New(st Store, settings Settings, provider Provider, journal problems.Store, target string) *Service {
	return &Service{store: st, settings: settings, provider: provider, journal: journal, target: target, wake: make(chan struct{}, 1)}
}
func (s *Service) Countries(ctx context.Context) ([]string, error) { return s.provider.Countries(ctx) }
func (s *Service) snapshot(ctx context.Context) (Snapshot, error) {
	cfg, err := s.settings.Get()
	if err != nil {
		return Snapshot{}, err
	}
	d, err := s.store.LoadAvailability(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	target, e := Target(s.target)
	if d.Target != target {
		d = Document{Target: target}
	}
	result := Snapshot{Document: d, Enabled: len(cfg.MonitoringCountries) > 0, TargetValid: e == nil, Running: s.running || s.requested, ManualAfterMS: d.ManualMS + int64(15*time.Minute/time.Millisecond)}
	result.Countries = []Country{}
	for _, code := range cfg.MonitoringCountries {
		c := Country{Code: code}
		for _, old := range d.Countries {
			if old.Code == code {
				c = old
				break
			}
		}
		result.Countries = append(result.Countries, c)
	}
	interval := cfg.MonitoringIntervalMinutes
	if interval == 0 {
		interval = 30
	}
	result.NextMS = d.ScheduledMS + int64(time.Duration(interval)*time.Minute/time.Millisecond)
	return result, nil
}
func (s *Service) Snapshot(ctx context.Context) (Snapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshot(ctx)
}
func (s *Service) Trigger(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	snap, err := s.snapshot(ctx)
	if err != nil {
		return err
	}
	if !snap.Enabled {
		return ErrDisabled
	}
	if !snap.TargetValid {
		_, err = Target(s.target)
		return err
	}
	if s.running || s.requested {
		return ErrBusy
	}
	if time.Now().UnixMilli() < snap.ManualAfterMS {
		return ErrCooldown
	}
	// Persist the cooldown before accepting, including across server restarts.
	snap.ManualMS = time.Now().UnixMilli()
	if err = s.store.SaveAvailability(ctx, snap.Document); err != nil {
		return err
	}
	s.requested = true
	select {
	case s.wake <- struct{}{}:
	default:
	}
	return nil
}
func (s *Service) Run(ctx context.Context) {
	for ctx.Err() == nil {
		s.check(ctx)
		timer := time.NewTimer(time.Minute)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-s.wake:
			timer.Stop()
		case <-timer.C:
		}
	}
}
func (s *Service) check(ctx context.Context) {
	s.mu.Lock()
	snap, err := s.snapshot(ctx)
	if err != nil {
		s.mu.Unlock()
		problems.Task(ctx, s.journal, "availability_monitor", err)
		return
	}
	force := s.requested
	s.requested = false
	old, loadErr := s.store.LoadAvailability(ctx)
	if loadErr != nil {
		s.mu.Unlock()
		problems.Task(ctx, s.journal, "availability_monitor", loadErr)
		return
	}
	if s.journal != nil {
		for _, previous := range old.Countries {
			retained := false
			for _, current := range snap.Countries {
				if current.Code == previous.Code && old.Target == snap.Target {
					retained = true
				}
			}
			if !retained {
				problems.SaveError(s.journal.ResolveProblem(ctx, "availability:"+old.Target+":"+previous.Code, "availability_disabled"))
			}
		}
	}
	if s.running || !snap.Enabled || !snap.TargetValid || !force && time.Now().UnixMilli() < snap.NextMS {
		if snap.Enabled && snap.TargetValid && !s.running {
			tasks.FromContext(ctx).Schedule(tasks.Availability, time.UnixMilli(snap.NextMS))
		}
		s.mu.Unlock()
		return
	}
	snap.StartedMS = time.Now().UnixMilli()
	if !force || snap.StartedMS >= snap.NextMS {
		snap.ScheduledMS = snap.StartedMS
	}
	if err = s.store.SaveAvailability(ctx, snap.Document); err != nil {
		s.mu.Unlock()
		problems.Task(ctx, s.journal, "availability_monitor", err)
		return
	}
	s.running = true
	s.mu.Unlock()
	tracker := tasks.FromContext(ctx)
	tracker.Begin(tasks.Availability)
	codes := make([]string, len(snap.Countries))
	for i, c := range snap.Countries {
		codes[i] = c.Code
	}
	work, cancel := context.WithTimeout(ctx, 3*time.Minute)
	results, measureErr := s.provider.Measure(work, snap.Target, codes)
	cancel()
	now := time.Now()
	for i := range snap.Countries {
		code := snap.Countries[i].Code
		p, ok := results[code]
		if !ok {
			p = Period{Status: Unknown, Reason: "provider_unavailable"}
		}
		Record(&snap.Countries[i], p, now)
	}
	snap.LastMS = now.UnixMilli()
	s.mu.Lock()
	saveCtx, saveCancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	err = s.store.SaveAvailability(saveCtx, snap.Document)
	saveCancel()
	s.running = false
	s.mu.Unlock()
	if err == nil && s.journal != nil {
		for _, c := range snap.Countries {
			key := "availability:" + snap.Target + ":" + c.Code
			if c.Current.Status == Available {
				problems.SaveError(s.journal.ResolveProblem(ctx, key, "availability_restored"))
			}
			if c.Current.Status == Unavailable || c.Current.Status == Partial {
				problems.SaveError(s.journal.ReportProblem(ctx, problems.Observation{Key: key, Kind: problems.Availability, Subject: c.Code, Detail: string(c.Current.Status), Condition: true}))
			}
		}
	}
	err = errors.Join(err, measureErr)
	tracker.End(tasks.Availability, err)
	cfg, _ := s.settings.Get()
	interval := cfg.MonitoringIntervalMinutes
	if interval < 30 {
		interval = 30
	}
	tracker.Schedule(tasks.Availability, time.UnixMilli(snap.ScheduledMS).Add(time.Duration(interval)*time.Minute))
	problems.Task(ctx, s.journal, "availability_monitor", err)
}
