package web_test

import (
	"context"
	"errors"
	"fmt"
	"github.com/go-chi/chi/v5"
	"laz/internal/common/queue"
	httpx "laz/internal/server/common/web"
	"laz/internal/server/storage/transport"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestRequestCancellationIsNotAProblem(t *testing.T) {
	for _, tc := range []struct {
		name         string
		cancel       bool
		failure      error
		panicHandler bool
		want         int
	}{
		{name: "client canceled", cancel: true, failure: context.Canceled},
		{name: "wrapped cancellation", cancel: true, failure: fmt.Errorf("query failed: %w", context.Canceled)},
		{name: "internal cancellation", failure: context.Canceled, want: 1},
		{name: "timeout", failure: context.DeadlineExceeded, want: 1},
		{name: "real failure after disconnect", cancel: true, failure: errors.New("database unavailable"), want: 1},
		{name: "panic after disconnect", cancel: true, panicHandler: true, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			q, e := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
			if e != nil {
				t.Fatal(e)
			}
			defer q.Close()
			st, e := transport.New(q, "")
			if e != nil {
				t.Fatal(e)
			}
			r := chi.NewRouter()
			r.Use(httpx.ProblemMiddleware(st))
			r.Get("/notifications", func(w http.ResponseWriter, r *http.Request) {
				if tc.panicHandler {
					panic("unexpected failure")
				}
				httpx.StoreError(w, tc.failure)
			})
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if tc.cancel {
				cancel()
			}
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest("GET", "/notifications", nil).WithContext(ctx))
			items, _, e := st.ListProblems(context.Background(), "", 0)
			if e != nil || len(items) != tc.want {
				t.Fatalf("%+v %v", items, e)
			}
			if tc.want == 0 && (w.Code >= 500 || w.Body.Len() != 0) {
				t.Fatalf("cancellation returned an error: %d %s", w.Code, w.Body.String())
			}
		})
	}
}

func TestHTTPProblemCapture(t *testing.T) {
	q, err := queue.OpenSQLite(filepath.Join(t.TempDir(), "queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	st, err := transport.New(q, "")
	if err != nil {
		t.Fatal(err)
	}
	r := chi.NewRouter()
	r.Use(httpx.ProblemMiddleware(st))
	r.Get("/test/{id}", func(w http.ResponseWriter, r *http.Request) {
		httpx.PrivateError(w, 500, "internal error", errors.New("password=canary"))
	})
	r.Post("/test", func(w http.ResponseWriter, r *http.Request) {
		httpx.PrivateError(w, 400, "invalid request", errors.New("bad value"))
	})
	r.Get("/panic", func(http.ResponseWriter, *http.Request) { panic("token=canary") })
	r.Get("/sse", func(w http.ResponseWriter, r *http.Request) {
		if _, ok := w.(http.Flusher); !ok {
			t.Error("Flusher lost")
		}
		w.Write([]byte(": ping\n\n"))
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Error(err)
		}
	})
	for _, path := range []string{"/test/canary?password=canary", "/test/other", "/panic", "/sse"} {
		r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", path, nil))
	}
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/test", nil))
	items, _, err := st.ListProblems(context.Background(), "", 0)
	if err != nil || len(items) != 2 {
		t.Fatalf("problems %+v %v", items, err)
	}
	for _, item := range items {
		if strings.Contains(item.Subject, "canary") || item.Detail != "<redacted>" {
			t.Fatalf("secret leakage %+v", item)
		}
		if item.Subject == "GET /test/{id}" && item.Count != 2 {
			t.Fatal("requests not grouped")
		}
	}
}
