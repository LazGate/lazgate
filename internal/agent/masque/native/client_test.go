package native

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	masqueconfig "laz/internal/common/protocol/masque/config"
	"laz/internal/common/util"
)

func TestCollectStatsWaitsForReadinessAndAccounting(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	instance := util.New()
	accounting := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/stats" {
			t.Error("unexpected accounting path", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(Snapshot{InstanceID: instance, Traffic: []Traffic{}, Online: []util.UUID{}})
	})}
	defer accounting.Close()
	var readinessRequests atomic.Int32
	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/readyz" {
			t.Error("unexpected readiness path", r.URL.Path)
		}
		switch readinessRequests.Add(1) {
		case 1:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 3:
			// Until now the accounting socket was listening but serving no requests.
			go accounting.Serve(listener)
			w.WriteHeader(http.StatusOK)
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer health.Close()
	c := New(Options{StatsURL: "http://" + listener.Addr().String(), Integration: masqueconfig.Integration{HealthAddress: health.Listener.Addr().String()}})
	defer c.Close()
	c.http.Timeout = 100 * time.Millisecond
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	got, err := c.CollectStats(ctx)
	if err != nil || got.InstanceID != instance || readinessRequests.Load() != 3 {
		t.Fatalf("snapshot = %+v, error = %v, readiness requests = %d", got, err, readinessRequests.Load())
	}
}

func TestCollectStatsDoesNotReadAccountingWhenUnready(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/stats" {
			requests.Add(1)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer server.Close()
	c := New(Options{StatsURL: server.URL, Integration: masqueconfig.Integration{HealthAddress: server.Listener.Addr().String()}})
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.CollectStats(ctx); !errors.Is(err, context.DeadlineExceeded) || requests.Load() != 0 {
		t.Fatalf("error = %v, accounting requests = %d", err, requests.Load())
	}
}

func TestKickContract(t *testing.T) {
	id := util.New()
	for _, tc := range []struct {
		status int
		body   string
		ok     bool
	}{{200, `{"ok":true}`, true}, {200, `{"ok":false}`, false}, {500, `{"ok":false}`, false}, {400, `{"ok":false}`, false}, {200, `{`, false}, {200, `{"ok":true} {}`, false}, {302, `{"ok":true}`, false}} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || r.URL.RequestURI() != "/kickAuth" || r.Header.Get("Content-Type") != "application/json" || r.ContentLength <= 0 || len(r.TransferEncoding) > 0 || r.Header.Get("Origin") != "" {
				t.Error("invalid kick request", r)
			}
			raw, _ := io.ReadAll(r.Body)
			if string(raw) != fmt.Sprintf(`{"id":%q}`, id.String()) {
				t.Error(string(raw))
			}
			w.WriteHeader(tc.status)
			fmt.Fprint(w, tc.body)
		}))
		c := New(Options{StatsURL: s.URL})
		err := c.Kick(context.Background(), id)
		if (err == nil) != tc.ok {
			t.Fatal(tc, err)
		}
		if c.Kick(context.Background(), util.UUID{}) == nil {
			t.Fatal("zero UUID accepted")
		}
		c.Close()
		s.Close()
	}
}

func TestStatsContract(t *testing.T) {
	id, instance := util.New(), util.New()
	want := Snapshot{InstanceID: instance, Traffic: []Traffic{{ID: id, RX: 123, TX: 456}}, Online: []util.UUID{id}}
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		if r.Method != "GET" || r.URL.RequestURI() != "/stats" || r.Header.Get("Authorization") != "" {
			t.Error("unexpected request", r.Method, r.URL)
		}
		_ = json.NewEncoder(w).Encode(want)
	}))
	defer server.Close()
	c := New(Options{StatsURL: server.URL})
	defer c.Close()
	for i := 0; i < 2; i++ {
		got, err := c.Stats(context.Background())
		if err != nil || got.InstanceID != instance || len(got.Traffic) != 1 || got.Traffic[0] != want.Traffic[0] || got.Online[0] != id {
			t.Fatal(got, err)
		}
	}
	if requests != 2 {
		t.Fatal(requests)
	}
}
func TestStatsRejectsPartialInvalidAndOverflow(t *testing.T) {
	id, instance := util.New().String(), util.New().String()
	for _, body := range []string{
		`{}`, `{"instance_id":"bad","traffic":[],"online":[]}`,
		fmt.Sprintf(`{"instance_id":%q,"traffic":[{"id":%q,"tx_bytes":4}],"online":[]}`, instance, id),
		fmt.Sprintf(`{"instance_id":%q,"traffic":[{"id":%q,"rx_bytes":18446744073709551615,"tx_bytes":4}],"online":[]}`, instance, id),
		fmt.Sprintf(`{"instance_id":%q,"traffic":[],"online":[%q,%q]}`, instance, id, id),
		fmt.Sprintf(`{"instance_id":%q,"traffic":[{"id":%q,"rx_bytes":1,"tx_bytes":2},{"id":%q,"rx_bytes":1,"tx_bytes":2}],"online":[]}`, instance, id, id),
		fmt.Sprintf(`{"instance_id":%q,"traffic":[],"online":[]} {}`, instance),
		fmt.Sprintf(`{"instance_id":%q,"traffic":[],"online":null}`, instance),
	} {
		t.Run(body, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, body) }))
			defer server.Close()
			c := New(Options{StatsURL: server.URL})
			defer c.Close()
			if got, err := c.Stats(context.Background()); err == nil || !got.InstanceID.IsZero() {
				t.Fatal("accepted invalid snapshot", got, err)
			}
		})
	}
}
func TestStatsDoesNotFollowRedirects(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("redirect followed") }))
	defer target.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, target.URL, http.StatusFound) }))
	defer server.Close()
	c := New(Options{StatsURL: server.URL})
	defer c.Close()
	if _, err := c.Stats(context.Background()); err == nil {
		t.Fatal("redirect accepted")
	}
}
