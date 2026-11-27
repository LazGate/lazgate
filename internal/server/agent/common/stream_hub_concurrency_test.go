package common

import (
	"laz/internal/common/util"
	"laz/internal/server/common/installationstreams"
	"sync"
	"testing"
)

func TestStreamHubLateUnregisterKeepsReplacement(t *testing.T) {
	hub := NewStreamHub[int, int]()
	id, installation := util.New(), util.New()
	closing, release := make(chan struct{}), make(chan struct{})
	old := NewStreamNode[int, int](id, installation, func() { close(closing); <-release }, 1, 1)
	next := NewStreamNode[int, int](id, installation, nil, 1, 1)
	hub.Register(id, old)
	done := make(chan struct{})
	go func() { hub.Register(id, next); close(done) }()
	<-closing
	if hub.Get(id) != next {
		t.Error("replacement not visible while old stream closes")
	}
	unregistered := make(chan struct{})
	go func() { hub.Unregister(id, old); close(unregistered) }()
	close(release)
	<-done
	<-unregistered
	if hub.Get(id) != next || !next.Open() || old.Open() {
		t.Fatal("late unregister removed or closed replacement")
	}
	hub.Unregister(id, next)
	if hub.Get(id) != nil {
		t.Fatal("current stream not removed")
	}
}

func TestStreamHubConcurrentReplacements(t *testing.T) {
	var hub StreamHub[int, int]
	id, installation := util.New(), util.New()
	const count = 64
	nodes := make([]*StreamNode[int, int], count)
	for i := range nodes {
		nodes[i] = NewStreamNode[int, int](id, installation, nil, 1, 1)
	}
	start := make(chan struct{})
	var wg sync.WaitGroup
	for _, node := range nodes {
		wg.Add(1)
		go func() { defer wg.Done(); <-start; hub.Register(id, node); _ = hub.Get(id) }()
	}
	close(start)
	wg.Wait()
	current := hub.Get(id)
	if current == nil || !current.Open() {
		t.Fatal("current stream missing or closed")
	}
	for _, node := range nodes {
		if node == current {
			continue
		}
		if node.Open() {
			t.Fatal("replaced stream remained open")
		}
		wg.Add(1)
		go func() { defer wg.Done(); hub.Unregister(id, node) }()
	}
	wg.Wait()
	if hub.Get(id) != current || !current.Open() {
		t.Fatal("old unregister affected current stream")
	}
	hub.Unregister(id, current)
}

func TestStreamHubReplacementConcurrentWithInstallationDisable(t *testing.T) {
	for i := 0; i < 50; i++ {
		hub := NewStreamHub[int, int]()
		var registry installationstreams.Registry
		id, installation := util.New(), util.New()
		if err := registry.Activate(installation, func() error { return nil }); err != nil {
			t.Fatal(err)
		}
		info := registry.Lookup(installation)
		old := NewStreamNode[int, int](id, installation, nil, 1, 1)
		next := NewStreamNode[int, int](id, installation, nil, 1, 1)
		if err := info.Register(old); err != nil {
			t.Fatal(err)
		}
		if err := info.Register(next); err != nil {
			t.Fatal(err)
		}
		hub.Register(id, old)
		var wg sync.WaitGroup
		wg.Add(3)
		go func() { defer wg.Done(); hub.Register(id, next) }()
		go func() { defer wg.Done(); hub.Unregister(id, old) }()
		go func() {
			defer wg.Done()
			if err := registry.Disable([]util.UUID{installation}, func() error { return nil }); err != nil {
				t.Error(err)
			}
		}()
		wg.Wait()
		if old.Open() || next.Open() {
			t.Fatal("disabled stream remained open")
		}
		if hub.Get(id) != next {
			t.Fatal("old unregister removed replacement")
		}
		hub.Unregister(id, next)
		if hub.Get(id) != nil {
			t.Fatal("closed stream retained after unregister")
		}
	}
}
