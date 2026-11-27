package main

import (
	"context"
	"laz/internal/server/common/config"
	"net/http"
	_ "net/http/pprof"
	"os"
	"os/signal"
	"syscall"
	"testing"
)

// Opt-in actual server entrypoint with pprof, only for disposable load fixtures.
func TestLoadServer(t *testing.T) {
	if os.Getenv("LAZ_LOAD_SERVER") != "1" {
		t.Skip("isolated load experiment")
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	profiler := &http.Server{Addr: ":6060"}
	go func() { _ = profiler.ListenAndServe() }()
	defer profiler.Close()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err = run(ctx, cfg); err != nil {
		t.Fatal(err)
	}
}
