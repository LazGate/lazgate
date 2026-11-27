// Package installationstreams coordinates installation access and open streams.
package installationstreams

import (
	"errors"
	"laz/internal/common/util"
	"log/slog"
	"sort"
	"sync"
)

var ErrDisabled = errors.New("installation disabled")

type Stream interface {
	MarkClosed()
	Close()
}

type Registry struct{ installations sync.Map } // util.UUID -> *Info

type Info struct {
	mu       sync.Mutex
	registry *Registry
	id       util.UUID
	streams  map[Stream]struct{}
}

// Activate reserves the object before committing creation, so a concurrent
// disable cannot miss an installation already visible in the database.
func (r *Registry) Activate(id util.UUID, persist func() error) error {
	info := &Info{registry: r, id: id, streams: make(map[Stream]struct{})}
	info.mu.Lock()
	defer info.mu.Unlock()
	if _, loaded := r.installations.LoadOrStore(id, info); loaded {
		return errors.New("installation already registered")
	}
	if err := persist(); err != nil {
		r.installations.CompareAndDelete(id, info)
		return err
	}
	return nil
}

func (r *Registry) Lookup(id util.UUID) *Info {
	value, ok := r.installations.Load(id)
	if !ok {
		return nil
	}
	return value.(*Info)
}

// Register never creates an installation. A stale authorization cannot attach
// to an object removed by Disable, even if another object uses the same ID.
func (i *Info) Register(stream Stream) error {
	if i == nil {
		return ErrDisabled
	}
	i.mu.Lock()
	defer i.mu.Unlock()
	if i.registry.Lookup(i.id) != i {
		return ErrDisabled
	}
	i.streams[stream] = struct{}{}
	return nil
}

func (i *Info) Unregister(stream Stream) {
	i.mu.Lock()
	delete(i.streams, stream)
	i.mu.Unlock()
}

// Disable marks streams before persistence and closes them after releasing all
// installation mutexes. No second scan of the registry or stream lists is needed.
func (r *Registry) Disable(ids []util.UUID, persist func() error) error {
	ids = append([]util.UUID(nil), ids...)
	sort.Slice(ids, func(a, b int) bool { return ids[a].String() < ids[b].String() })
	var infos []*Info
	var streams []Stream
	for n, id := range ids {
		if n > 0 && ids[n-1] == id {
			continue
		}
		info := r.Lookup(id)
		if info == nil {
			continue
		}
		info.mu.Lock()
		if r.Lookup(id) != info {
			info.mu.Unlock()
			continue
		}
		infos = append(infos, info)
		for stream := range info.streams {
			stream.MarkClosed()
			streams = append(streams, stream)
		}
		clear(info.streams)
	}
	err := persist()
	for _, info := range infos {
		r.installations.CompareAndDelete(info.id, info)
	}
	for n := len(infos) - 1; n >= 0; n-- {
		infos[n].mu.Unlock()
	}
	for _, stream := range streams {
		closeStream(stream)
	}
	return err
}

func closeStream(stream Stream) {
	defer func() {
		if err := recover(); err != nil {
			slog.Warn("installation stream close panicked", "panic", err)
		}
	}()
	stream.Close()
}

func (r *Registry) Close() {
	var ids []util.UUID
	r.installations.Range(func(key, value any) bool { ids = append(ids, key.(util.UUID)); return true })
	_ = r.Disable(ids, func() error { return nil })
}
