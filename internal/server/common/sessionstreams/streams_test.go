package sessionstreams

import (
	"context"
	"errors"
	"laz/internal/common/digest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"laz/internal/common/util"
)

func register(t *testing.T, r *Registry, session Session, close func() error) *Stream {
	t.Helper()
	s, err := r.Register(context.Background(), r.AddSession(session), session.TokenHash, close)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}
func sessionCount(r *Registry) int {
	n := 0
	r.sessions.Range(func(_, _ any) bool { n++; return true })
	return n
}
func TestSinglePassChange(t *testing.T) {
	r := &Registry{}
	identity := util.New()
	session := Session{ID: util.New(), IdentityID: identity}
	var closed atomic.Int32
	first := register(t, r, session, func() error { closed.Add(1); return nil })
	second := register(t, r, session, func() error { closed.Add(1); return nil })
	keep := register(t, r, Session{ID: util.New(), IdentityID: identity}, nil)
	change := r.LockSession(session.ID)
	change.Remove()
	if first.Open() || second.Open() || !keep.Open() || closed.Load() != 0 {
		t.Fatal("detach must mark streams before physical close")
	}
	change.Finish()
	if s, err := r.Register(context.Background(), first.info, digest.SHA256{}, nil); s != nil || !errors.Is(err, ErrClosed) {
		t.Fatal("late registration accepted", err)
	}
	if closed.Load() != 2 || sessionCount(r) != 1 {
		t.Fatal("detach missed streams")
	}
}

func TestCloseFailuresAreIsolated(t *testing.T) {
	r := &Registry{}
	id := util.New()
	var closed atomic.Int32
	register(t, r, Session{ID: id}, func() error { panic("broken transport") })
	register(t, r, Session{ID: id}, func() error { return errors.New("broken transport") })
	register(t, r, Session{ID: id}, func() error { closed.Add(1); return nil })
	r.Close(Scope{SessionID: id})
	if closed.Load() != 1 || sessionCount(r) != 0 {
		t.Fatal("one failure prevented closing other streams")
	}
}
func TestStaleSessionCannotRegister(t *testing.T) {
	r := &Registry{}
	session := Session{ID: util.New()}
	old := r.AddSession(session)
	r.Close(Scope{SessionID: session.ID})
	replacement := r.AddSession(session)
	if old == replacement {
		t.Fatal("session object reused")
	}
	if s, err := r.Register(context.Background(), old, digest.SHA256{}, nil); s != nil || !errors.Is(err, ErrClosed) {
		t.Fatal("old authorization resurrected stream")
	}
	s, err := r.Register(context.Background(), replacement, digest.SHA256{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
}
func TestSessionLocksAreIndependent(t *testing.T) {
	r := &Registry{}
	first := r.AddSession(Session{ID: util.New()})
	second := r.AddSession(Session{ID: util.New()})
	first.mu.Lock()
	defer first.mu.Unlock()
	done := make(chan error, 1)
	go func() {
		s, err := r.Register(context.Background(), second, digest.SHA256{}, nil)
		if s != nil {
			s.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Second):
		t.Fatal("unrelated session mutex blocked registration")
	}
}

func TestActivityClosesMarkedStream(t *testing.T) {
	r := &Registry{}
	var closes atomic.Int32
	s := register(t, r, Session{ID: util.New()}, func() error { closes.Add(1); return nil })
	change := r.LockSession(s.session.ID)
	change.Remove()
	done := make(chan error, 1)
	go func() { done <- s.Check() }()
	change.Finish()
	if err := <-done; !errors.Is(err, ErrClosed) || closes.Load() != 1 {
		t.Fatal("activity did not close marked stream")
	}

	s.Close()
	if closes.Load() != 1 {
		t.Fatal("closed transport more than once")
	}
}
func TestIdleExpiryAndDisconnect(t *testing.T) {
	for _, expires := range []bool{false, true} {
		r := &Registry{}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		session := Session{ID: util.New()}
		if expires {
			session.ExpiresAt = time.Now().Add(30 * time.Millisecond)
		}
		done := make(chan struct{})
		s, err := r.Register(ctx, r.AddSession(session), session.TokenHash, func() error { close(done); return nil })
		if err != nil {
			t.Fatal(err)
		}
		if !expires {
			cancel()
		}
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Fatal("idle stream not closed")
		}
		if s.Open() {
			t.Fatal("closed stream still open")
		}
	}
}
func TestConcurrentRegistrationAndChange(t *testing.T) {
	r := &Registry{}
	id := util.New()
	info := r.AddSession(Session{ID: id})
	var wg sync.WaitGroup
	for i := 0; i < 24; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, _ := r.Register(context.Background(), info, digest.SHA256{}, nil)
			if s != nil {
				s.Check()
				s.Close()
			}
		}()
	}
	for i := 0; i < 24; i++ {
		r.Close(Scope{SessionID: id})
	}
	wg.Wait()
	r.Close(Scope{SessionID: id})
	if sessionCount(r) != 0 {
		t.Fatal("registry leaked streams")
	}
}

func TestMissingSessionCannotBeCreatedByStream(t *testing.T) {
	r := &Registry{}
	if s, err := r.Register(context.Background(), nil, digest.SHA256{}, nil); s != nil || !errors.Is(err, ErrClosed) {
		t.Fatal(s, err)
	}
	if sessionCount(r) != 0 {
		t.Fatal("registration created a session")
	}
}

func TestPermissionChangeRejectsStaleAuthorization(t *testing.T) {
	r := &Registry{}
	identity := util.New()
	old := register(t, r, Session{ID: util.New(), IdentityID: identity}, nil)
	keep := register(t, r, Session{ID: util.New(), IdentityID: util.New()}, nil)
	scope := Scope{IdentityID: identity}
	r.RefreshPermissions(scope)
	if old.Open() || !keep.Open() {
		t.Fatal("incorrect affected streams")
	}
	if stream, err := r.Register(context.Background(), old.info, digest.SHA256{}, nil); stream != nil || !errors.Is(err, ErrClosed) {
		t.Fatal("stale authorization accepted")
	}
	fresh := r.Lookup(old.session.ID, old.session.TokenHash)
	stream, err := r.Register(context.Background(), fresh, digest.SHA256{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	r.Close(scope)
	r.RefreshPermissions(scope)
	if r.Lookup(old.session.ID, old.session.TokenHash) != nil {
		t.Fatal("permission update resurrected revoked session")
	}
}

func TestConcurrentPermissionsAndRevocation(t *testing.T) {
	for i := 0; i < 100; i++ {
		r := &Registry{}
		stream := register(t, r, Session{ID: util.New()}, nil)
		scope := Scope{SessionID: stream.session.ID}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); r.RefreshPermissions(scope) }()
		go func() { defer wg.Done(); r.Close(scope) }()
		wg.Wait()
		if stream.Open() || sessionCount(r) != 0 {
			t.Fatal("revoked session survived concurrent permission change")
		}
	}
}

func TestStorageChangeUsesSessionMutex(t *testing.T) {
	r := &Registry{}
	session := Session{ID: util.New()}
	old := r.AddSession(session)
	change := r.LockSession(session.ID)
	if old.mu.TryLock() {
		old.mu.Unlock()
		t.Fatal("storage change did not hold SessionInfo mutex")
	}
	other := r.LockSession(util.New())
	other.Finish()
	done := make(chan error, 1)
	go func() {
		stream, err := r.Register(context.Background(), old, digest.SHA256{}, nil)
		if stream != nil {
			stream.Close()
		}
		done <- err
	}()
	change.Update(session)
	change.Finish()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal("registration failed after update", err)
		}
	case <-time.After(time.Second):
		t.Fatal("registration deadlocked")
	}
}

func TestStorageChangeClosesOutsideMutex(t *testing.T) {
	r := &Registry{}
	session := Session{ID: util.New()}
	info := r.AddSession(session)
	stream, err := r.Register(context.Background(), info, digest.SHA256{}, func() error {
		if !info.mu.TryLock() {
			t.Error("physical close held session mutex")
		} else {
			info.mu.Unlock()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	change := r.LockSession(session.ID)
	change.Remove()
	if stream.Open() {
		t.Fatal("stream not marked closed")
	}
	change.Finish()
	if r.Lookup(session.ID, session.TokenHash) != nil {
		t.Fatal("revoked session retained")
	}
}

func TestStorageChangesSerializeOnSameSession(t *testing.T) {
	r := &Registry{}
	session := Session{ID: util.New()}
	r.AddSession(session)
	first := r.LockSession(session.ID)
	done := make(chan struct{})
	go func() { next := r.LockSession(session.ID); next.Remove(); next.Finish(); close(done) }()
	first.Update(session)
	first.Finish()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("waiting mutation deadlocked")
	}
	if r.Lookup(session.ID, session.TokenHash) != nil {
		t.Fatal("serialized revocation did not remove session")
	}
}

func TestRefreshKeepsSessionAndConnections(t *testing.T) {
	r := &Registry{}
	oldHash, newHash := digest.SHA256{1}, digest.SHA256{2}
	session := Session{ID: util.New(), TokenHash: oldHash, AccessExpiresAt: time.Now().Add(time.Hour), ExpiresAt: time.Now().Add(2 * time.Hour)}
	info := r.AddSession(session)
	stream, err := r.Register(context.Background(), info, oldHash, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close(Scope{All: true})
	change := r.LockSession(session.ID)
	session.TokenHash = newHash
	session.AccessExpiresAt = time.Now().Add(2 * time.Hour)
	session.ExpiresAt = time.Now().Add(3 * time.Hour)
	change.Update(session)
	change.Finish()
	if r.Lookup(session.ID, newHash) != info || !stream.Open() {
		t.Fatal("refresh replaced session or closed connection")
	}
	if s, err := r.Register(context.Background(), info, oldHash, nil); s != nil || !errors.Is(err, ErrClosed) {
		t.Fatal("old access authorized a new connection")
	}
	fresh, err := r.Register(context.Background(), info, newHash, nil)
	if err != nil {
		t.Fatal(err)
	}
	fresh.Close()
	if !stream.Open() || r.Lookup(session.ID, newHash) != info {
		t.Fatal("closing one connection affected session")
	}
}

func TestAccessExpiryKeepsExistingConnection(t *testing.T) {
	r := &Registry{}
	session := Session{ID: util.New(), AccessExpiresAt: time.Now().Add(time.Hour), ExpiresAt: time.Now().Add(2 * time.Hour)}
	info := r.AddSession(session)
	stream, err := r.Register(context.Background(), info, session.TokenHash, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close(Scope{All: true})
	// Move only the access deadline into the past; the session is still live.
	change := r.LockSession(session.ID)
	session.AccessExpiresAt = time.Now().Add(-time.Second)
	change.Update(session)
	change.Finish()
	r.expire(info)
	if !stream.Open() || stream.Check() != nil || r.Lookup(session.ID, session.TokenHash) != info {
		t.Fatal("access expiry closed session")
	}
	if s, err := r.Register(context.Background(), info, session.TokenHash, nil); s != nil || !errors.Is(err, ErrClosed) {
		t.Fatal("expired access registered connection")
	}
}

func TestOldExpiryCallbackDoesNotCloseRefreshedSession(t *testing.T) {
	r := &Registry{}
	session := Session{ID: util.New(), ExpiresAt: time.Now().Add(time.Hour)}
	info := r.AddSession(session)
	stream, err := r.Register(context.Background(), info, session.TokenHash, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close(Scope{All: true})
	change := r.LockSession(session.ID)
	// Simulate a queued timer that became due while storage owned the mutex.
	info.session.ExpiresAt = time.Now().Add(-time.Second)
	done := make(chan struct{})
	go func() { r.expire(info); close(done) }()
	session.ExpiresAt = time.Now().Add(2 * time.Hour)
	change.Update(session)
	change.Finish()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("expiry callback deadlocked")
	}
	if !stream.Open() || r.Lookup(session.ID, session.TokenHash) != info {
		t.Fatal("stale timer closed refreshed session")
	}
}
