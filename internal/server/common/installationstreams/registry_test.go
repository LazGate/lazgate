package installationstreams

import (
	"laz/internal/common/util"
	"sync/atomic"
	"testing"
)

type testStream struct {
	open    atomic.Bool
	closeFn func()
}

func (s *testStream) MarkClosed() { s.open.Store(false) }
func (s *testStream) Close() {
	s.MarkClosed()
	if s.closeFn != nil {
		s.closeFn()
	}
}
func TestDisableUsesInstallationMutexAndIsolatesCloses(t *testing.T) {
	var registry Registry
	first, other := util.New(), util.New()
	for _, id := range []util.UUID{first, other} {
		if err := registry.Activate(id, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
	}
	info := registry.Lookup(first)
	a, b := &testStream{closeFn: func() { panic("close failed") }}, &testStream{}
	a.open.Store(true)
	b.open.Store(true)
	var closed atomic.Bool
	b.closeFn = func() {
		if !info.mu.TryLock() {
			t.Error("close holds mutex")
		} else {
			info.mu.Unlock()
		}
		closed.Store(true)
	}
	if err := info.Register(a); err != nil {
		t.Fatal(err)
	}
	if err := info.Register(b); err != nil {
		t.Fatal(err)
	}
	if err := registry.Disable([]util.UUID{first}, func() error {
		if info.mu.TryLock() {
			info.mu.Unlock()
			t.Error("persistence does not hold installation mutex")
		}
		if a.open.Load() || b.open.Load() {
			t.Error("streams not marked closed")
		}
		// An unrelated installation remains independently usable.
		keep := &testStream{}
		if err := registry.Lookup(other).Register(keep); err != nil {
			t.Error(err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if !closed.Load() || registry.Lookup(first) != nil || registry.Lookup(other) == nil {
		t.Fatal("incorrect disable scope or failed close isolation")
	}
	if err := info.Register(&testStream{}); err == nil {
		t.Fatal("stale object accepted stream")
	}
}
func TestDisconnectKeepsInstallationAndOtherStreams(t *testing.T) {
	var registry Registry
	id := util.New()
	if err := registry.Activate(id, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	info := registry.Lookup(id)
	a, b := &testStream{}, &testStream{}
	a.open.Store(true)
	b.open.Store(true)
	if err := info.Register(a); err != nil {
		t.Fatal(err)
	}
	if err := info.Register(b); err != nil {
		t.Fatal(err)
	}
	a.Close()
	info.Unregister(a)
	if registry.Lookup(id) != info || !b.open.Load() || len(info.streams) != 1 {
		t.Fatal("disconnect removed installation or another stream")
	}
	registry.Close()
}
