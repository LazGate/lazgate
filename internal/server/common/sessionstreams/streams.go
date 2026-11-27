// Package sessionstreams owns transport-independent session stream lifetimes.
package sessionstreams

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"laz/internal/common/digest"
	"laz/internal/common/util"
)

var ErrClosed = errors.New("session stream closed")

type Session struct {
	ID              util.UUID
	IdentityID      util.UUID
	UserID          util.UUID
	ExpiresAt       time.Time // Session deadline, independent of access expiry.
	AccessExpiresAt time.Time
	TokenHash       digest.SHA256
}

type Scope struct {
	All        bool
	SessionID  util.UUID
	IdentityID util.UUID
	UserID     util.UUID
}

func (s Scope) matches(session Session) bool {
	if !s.All && s.SessionID.IsZero() && s.IdentityID.IsZero() && s.UserID.IsZero() {
		return false
	}
	return (s.SessionID.IsZero() || s.SessionID == session.ID) &&
		(s.IdentityID.IsZero() || s.IdentityID == session.IdentityID) &&
		(s.UserID.IsZero() || s.UserID == session.UserID)
}

type Registry struct {
	sessions sync.Map // util.UUID -> *SessionInfo
	// Set before serving requests. Called under SessionInfo.mu on session expiry.
	Expire func(util.UUID) error
}

type SessionInfo struct {
	mu      sync.Mutex
	session Session
	streams map[*Stream]struct{}
	timer   *time.Timer
}

// AddSession restores an active session at startup. Runtime changes use LockSession.
// Stream registration must never recreate an absent session.
func (r *Registry) AddSession(session Session) *SessionInfo {
	if session.ID.IsZero() || (!session.ExpiresAt.IsZero() && !time.Now().Before(session.ExpiresAt)) {
		return nil
	}
	info := &SessionInfo{session: session, streams: make(map[*Stream]struct{})}
	info.mu.Lock()
	actual, loaded := r.sessions.LoadOrStore(session.ID, info)
	if !loaded {
		r.armExpiry(info)
	}
	info.mu.Unlock()
	return actual.(*SessionInfo)
}

func (r *Registry) Lookup(id util.UUID, tokenHash digest.SHA256) *SessionInfo {
	raw, found := r.sessions.Load(id)
	if !found {
		return nil
	}
	info := raw.(*SessionInfo)
	info.mu.Lock()
	defer info.mu.Unlock()
	if current, ok := r.sessions.Load(id); !ok || current != info {
		return nil
	}
	if info.session.TokenHash != tokenHash {
		return nil
	}
	return info
}

type Stream struct {
	session        Session
	open           atomic.Bool
	ctx            context.Context
	cancel         context.CancelFunc
	closeTransport func() error
	once           sync.Once
	info           *SessionInfo
}

func (s *Stream) Open() bool               { return s.open.Load() }
func (s *Stream) Context() context.Context { return s.ctx }
func (s *Stream) Check() error {
	if !s.Open() || s.ctx.Err() != nil {
		s.Close()
		return ErrClosed
	}
	return nil
}

// Close isolates transport errors and panics so other streams can still close.
func (s *Stream) Close() {
	s.open.Store(false)
	s.once.Do(func() {
		s.cancel()
		s.info.mu.Lock()
		delete(s.info.streams, s)
		s.info.mu.Unlock()
		if s.closeTransport != nil {
			defer func() {
				if v := recover(); v != nil {
					slog.Warn("stream close panicked", "session_id", s.session.ID, "panic", v)
				}
			}()
			if err := s.closeTransport(); err != nil {
				slog.Warn("stream close failed", "session_id", s.session.ID, "error", err)
			}
		}
	})
}

// Register checks map membership under the session mutex. No database lookup
// and no lazy session creation are allowed on this path.
func (r *Registry) Register(parent context.Context, info *SessionInfo, tokenHash digest.SHA256, closeTransport func() error) (*Stream, error) {
	if info == nil {
		return nil, ErrClosed
	}
	info.mu.Lock()
	current, found := r.sessions.Load(info.session.ID)
	if !found || current != info || info.session.TokenHash != tokenHash || (!info.session.AccessExpiresAt.IsZero() && !time.Now().Before(info.session.AccessExpiresAt)) || parent.Err() != nil || (!info.session.ExpiresAt.IsZero() && !time.Now().Before(info.session.ExpiresAt)) {
		info.mu.Unlock()
		return nil, ErrClosed
	}
	ctx, cancel := context.WithCancel(parent)
	s := &Stream{session: info.session, ctx: ctx, cancel: cancel, closeTransport: closeTransport, info: info}
	s.open.Store(true)
	info.streams[s] = struct{}{}
	info.mu.Unlock()
	context.AfterFunc(ctx, s.Close)
	return s, nil
}

func (r *Registry) detach(info *SessionInfo) []*Stream {
	info.mu.Lock()
	defer info.mu.Unlock()
	if !r.sessions.CompareAndDelete(info.session.ID, info) {
		return nil
	}
	return info.detachStreams()
}

// Caller holds info.mu. A stopped timer may already be running, so expire
// rechecks the current deadline under that same mutex before closing anything.
func (r *Registry) armExpiry(info *SessionInfo) {
	if info.timer != nil {
		info.timer.Stop()
	}
	if !info.session.ExpiresAt.IsZero() {
		info.timer = time.AfterFunc(time.Until(info.session.ExpiresAt), func() { r.expire(info) })
	}
}

func (r *Registry) expire(info *SessionInfo) {
	info.mu.Lock()
	current, exists := r.sessions.Load(info.session.ID)
	if !exists || current != info || info.session.ExpiresAt.IsZero() || time.Now().Before(info.session.ExpiresAt) {
		info.mu.Unlock()
		return
	}
	streams := info.detachStreams()
	var err error
	if r.Expire != nil {
		err = r.Expire(info.session.ID)
	}
	if err == nil {
		r.sessions.CompareAndDelete(info.session.ID, info)
	} else {
		slog.Error("expire session failed", "session_id", info.session.ID, "error", err)
		info.timer = time.AfterFunc(time.Second, func() { r.expire(info) })
	}
	info.mu.Unlock()
	for _, stream := range streams {
		stream.Close()
	}
}

func (info *SessionInfo) snapshot() Session {
	info.mu.Lock()
	defer info.mu.Unlock()
	return info.session
}

// Caller holds the session mutex.
func (info *SessionInfo) detachStreams() []*Stream {
	if info.timer != nil {
		info.timer.Stop()
	}
	streams := make([]*Stream, 0, len(info.streams))
	for stream := range info.streams {
		stream.open.Store(false)
		streams = append(streams, stream)
	}
	clear(info.streams)
	return streams
}

// Close removes affected sessions in one pass, then closes their transports.
func (r *Registry) Close(scope Scope) {
	var affected []*Stream
	detachID := func(id util.UUID) {
		for {
			current, ok := r.sessions.Load(id)
			if !ok || !scope.matches(current.(*SessionInfo).snapshot()) {
				return
			}
			affected = append(affected, r.detach(current.(*SessionInfo))...)
			if _, present := r.sessions.Load(id); !present {
				return
			}
		}
	}
	if !scope.SessionID.IsZero() {
		detachID(scope.SessionID)
	} else {
		r.sessions.Range(func(key, value any) bool {
			if scope.matches(value.(*SessionInfo).snapshot()) {
				detachID(key.(util.UUID))
			}
			return true
		})
	}
	for _, stream := range affected {
		stream.Close()
	}
}

// RefreshPermissions runs after the access change is committed. Replace only
// the still-current session object; never recreate an entry removed by logout.
// Requests authorized before the change retain the old pointer and cannot use
// the replacement. No session data is re-read from storage.
func (r *Registry) RefreshPermissions(scope Scope) {
	var streams []*Stream
	r.sessions.Range(func(_, value any) bool {
		old := value.(*SessionInfo)
		session := old.snapshot()
		if !scope.matches(session) {
			return true
		}
		for {
			old.mu.Lock()
			current, found := r.sessions.Load(session.ID)
			replaced := found && current == old
			if replaced {
				streams = append(streams, old.detachStreams()...)
				r.publishSession(old.session)
			}
			old.mu.Unlock()
			if replaced {
				break
			}
			current, found = r.sessions.Load(session.ID)
			if !found || !scope.matches(current.(*SessionInfo).snapshot()) {
				break
			}
			old = current.(*SessionInfo)
		}
		return true
	})
	for _, s := range streams {
		s.Close()
	}
}

// Change holds the same SessionInfo mutex used by stream registration. Storage
// acquires it before starting a transaction and finishes after commit/rollback.
// Only storage reserves missing entries here; stream registration never does.
type Change struct {
	registry *Registry
	info     *SessionInfo
	streams  []*Stream
	updated  *Session
	remove   bool
}

func (r *Registry) LockSession(id util.UUID) *Change {
	for {
		candidate := &SessionInfo{session: Session{ID: id}, streams: make(map[*Stream]struct{})}
		raw, loaded := r.sessions.LoadOrStore(id, candidate)
		info := raw.(*SessionInfo)
		info.mu.Lock()
		if current, ok := r.sessions.Load(id); ok && current == info {
			return &Change{registry: r, info: info, remove: !loaded}
		}
		info.mu.Unlock()
	}
}

func (c *Change) Remove() {
	c.streams = append(c.streams, c.info.detachStreams()...)
	c.remove = true
	c.updated = nil
}

// Update changes token data without replacing SessionInfo or touching streams.
func (c *Change) Update(session Session) { c.updated = &session }

func (c *Change) Active() bool {
	return !c.remove && (c.info.session.ExpiresAt.IsZero() || time.Now().Before(c.info.session.ExpiresAt))
}

func (c *Change) Finish() {
	r, info := c.registry, c.info
	if nextSession := c.updated; nextSession != nil {
		info.session = *nextSession
		r.armExpiry(info)
	} else if c.remove {
		r.sessions.CompareAndDelete(info.session.ID, info)
	}
	info.mu.Unlock()
	for _, stream := range c.streams {
		stream.Close()
	}
}

// Caller holds the current SessionInfo mutex. The replacement is locked until
// its expiry timer is installed, so registration cannot observe partial setup.
func (r *Registry) publishSession(session Session) {
	next := &SessionInfo{session: session, streams: make(map[*Stream]struct{})}
	next.mu.Lock()
	r.sessions.Store(session.ID, next)
	r.armExpiry(next)
	next.mu.Unlock()
}
