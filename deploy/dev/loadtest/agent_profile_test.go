package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAgentProfileDisabled(t *testing.T) {
	stop, err := startAgentProfile("", "hysteria", time.Second)
	if err != nil || stop == nil {
		t.Fatalf("disabled profile: stop present=%v, err=%v", stop != nil, err)
	}
	stop()
}

func TestAgentProfileInvalidBind(t *testing.T) {
	if _, err := startAgentProfile("127.0.0.1:not-a-port", "hysteria", time.Second); err == nil {
		t.Fatal("invalid bind should fail")
	}
}

func TestAgentProfileStats(t *testing.T) {
	mux := agentProfileMux("amnezia", 30*time.Second, []string{t.TempDir() + "/missing.db"})
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/debug/agent/stats", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status: %d", w.Code)
	}
	var stats struct {
		Kind       string         `json:"kind"`
		Interval   float64        `json:"telemetry_interval_seconds"`
		Goroutines int            `json:"goroutines"`
		Memory     map[string]any `json:"mem_stats"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &stats); err != nil {
		t.Fatal(err)
	}
	if stats.Kind != "amnezia" || stats.Interval != 30 || stats.Goroutines < 1 || stats.Memory["TotalAlloc"] == nil {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestAgentProfileRoutes(t *testing.T) {
	mux := agentProfileMux("hysteria", time.Second, nil)
	for _, path := range []string{"/debug/pprof/", "/debug/pprof/profile", "/debug/pprof/heap", "/debug/pprof/allocs", "/debug/pprof/goroutine"} {
		_, pattern := mux.Handler(httptest.NewRequest(http.MethodGet, path, nil))
		if pattern == "" {
			t.Errorf("missing route %s", path)
		}
	}
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/debug/agent/stats", nil))
	if w.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST stats status: %d", w.Code)
	}
}
