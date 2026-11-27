package web

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"laz/internal/common/util"
	"laz/internal/server/common/events"
	"laz/internal/server/common/model"
	"laz/internal/server/common/sessionstreams"
)

type deliveryStore struct{ delivered bool }

func (s *deliveryStore) CreateEvent(e model.Event) (model.Event, error) { return e, nil }
func (s *deliveryStore) DeliverPending(_ context.Context, _ string, _ int, send func(model.Event) error) error {
	if err := send(model.Event{ID: util.MustParse("10000000-0000-4000-8000-000000000001"), Type: "test", PayloadJSON: "{}"}); err != nil {
		return err
	}
	s.delivered = true
	return nil
}

type failingStream struct {
	header    http.Header
	flushes   int
	failWrite bool
}

func (w *failingStream) Header() http.Header { return w.header }
func (w *failingStream) WriteHeader(int)     {}
func (w *failingStream) Write(p []byte) (int, error) {
	if w.failWrite && w.flushes > 0 {
		return 0, errors.New("write failed")
	}
	return len(p), nil
}
func (w *failingStream) Flush() { _ = w.FlushError() }
func (w *failingStream) FlushError() error {
	w.flushes++
	if w.flushes > 1 {
		return errors.New("flush failed")
	}
	return nil
}
func TestSSEDoesNotDeliverOnWriteOrFlushFailure(t *testing.T) {
	for _, write := range []bool{false, true} {
		st := &deliveryStore{}
		writer := &failingStream{header: http.Header{}, failWrite: write}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		err := StreamEvents(writer, httptest.NewRequest("GET", "/events", nil).WithContext(ctx), events.New(st), "admin:one", func() {}, testEventStreamSession())
		cancel()
		if err == nil || st.delivered {
			t.Fatalf("delivered despite failure: %v", err)
		}
	}
}

func testEventStreamSession() EventStreamSession {
	registry := &sessionstreams.Registry{}
	return EventStreamSession{Registry: registry, Info: registry.AddSession(sessionstreams.Session{ID: util.New()})}
}
func TestSSEStopsBeforeDeliveryWhenSessionCloses(t *testing.T) {
	st := &deliveryStore{}
	options := testEventStreamSession()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := StreamEvents(httptest.NewRecorder(), httptest.NewRequest("GET", "/events", nil).WithContext(ctx), events.New(st), "admin:one", func() { options.Registry.Close(sessionstreams.Scope{All: true}) }, options)
	if !errors.Is(err, ErrStreamClosed) || st.delivered {
		t.Fatalf("err=%v delivered=%v", err, st.delivered)
	}
}

type revokingDelivery struct {
	revoke    func()
	delivered int
}

func (s *revokingDelivery) CreateEvent(e model.Event) (model.Event, error) { return e, nil }
func (s *revokingDelivery) DeliverPending(_ context.Context, _ string, _ int, send func(model.Event) error) error {
	for i := 0; i < 2; i++ {
		if err := send(model.Event{ID: util.New(), Type: "test", PayloadJSON: "{}"}); err != nil {
			return err
		}
		s.delivered++
		s.revoke()
	}
	return nil
}
func TestSSEChecksOpenBeforeEveryEvent(t *testing.T) {
	options := testEventStreamSession()
	st := &revokingDelivery{revoke: func() { options.Registry.Close(sessionstreams.Scope{All: true}) }}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := StreamEvents(httptest.NewRecorder(), httptest.NewRequest("GET", "/events", nil).WithContext(ctx), events.New(st), "test", func() {}, options)
	if !errors.Is(err, ErrStreamClosed) || st.delivered != 1 {
		t.Fatal(err, st.delivered)
	}
}

func TestSSEClosesIdleHTTPStreamImmediately(t *testing.T) {
	options := testEventStreamSession()
	ready := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = StreamEvents(w, r, events.New(&deliveryStore{}), "test", func() { close(ready) }, options)
	}))
	defer server.Close()
	response, err := server.Client().Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	<-ready
	reader := bufio.NewReader(response.Body)
	if _, err := reader.ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	options.Registry.Close(sessionstreams.Scope{All: true})
	done := make(chan string, 1)
	go func() { raw, _ := io.ReadAll(reader); done <- string(raw) }()
	select {
	case raw := <-done:
		if strings.Contains(raw, "data:") {
			t.Fatal("event sent after logout", raw)
		}
	case <-time.After(time.Second):
		t.Fatal("idle stream was not closed")
	}
}

type blockedStreamWriter struct {
	header      http.Header
	writing     chan struct{}
	interrupted chan struct{}
	once        sync.Once
}

func (w *blockedStreamWriter) Header() http.Header { return w.header }
func (w *blockedStreamWriter) WriteHeader(int)     {}
func (w *blockedStreamWriter) Flush()              {}
func (w *blockedStreamWriter) Write(raw []byte) (int, error) {
	if strings.HasPrefix(string(raw), ": connected") {
		return len(raw), nil
	}
	close(w.writing)
	<-w.interrupted
	return 0, io.ErrClosedPipe
}
func (w *blockedStreamWriter) SetWriteDeadline(deadline time.Time) error {
	if !deadline.IsZero() && !deadline.After(time.Now()) {
		w.once.Do(func() { close(w.interrupted) })
	}
	return nil
}
func TestSSECloseInterruptsBlockedWrite(t *testing.T) {
	options := testEventStreamSession()
	w := &blockedStreamWriter{header: http.Header{}, writing: make(chan struct{}), interrupted: make(chan struct{})}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- StreamEvents(w, httptest.NewRequest("GET", "/events", nil).WithContext(ctx), events.New(&deliveryStore{}), "test", func() {}, options)
	}()
	select {
	case <-w.writing:
	case <-ctx.Done():
		t.Fatal("write did not start")
	}
	options.Registry.Close(sessionstreams.Scope{All: true})
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("blocked write unexpectedly succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("blocked write did not close")
	}
}
