package main

import (
	"encoding/json"
	"errors"
	"log"
	"net"
	"net/http"
	"net/http/pprof"
	"os"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Bind to :6060 inside Docker only with a host-loopback publication such as
// 127.0.0.1:16061:6060. These diagnostic endpoints are unauthenticated.
func startAgentProfile(addr, kind string, interval time.Duration, paths ...string) (func(), error) {
	if addr == "" {
		return func() {}, nil
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, err
	}
	server := &http.Server{
		Handler:           agentProfileMux(kind, interval, paths),
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       30 * time.Second,
	}
	go func() {
		if err := server.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("agent profile HTTP: %v", err)
		}
	}()
	log.Printf("agent %s profiling listening on %s (unauthenticated)", kind, listener.Addr())
	return func() { _ = server.Close() }, nil
}

func agentProfileMux(kind string, interval time.Duration, paths []string) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /debug/pprof/", pprof.Index)
	mux.HandleFunc("GET /debug/pprof/profile", pprof.Profile)
	mux.HandleFunc("GET /debug/pprof/symbol", pprof.Symbol)
	mux.HandleFunc("GET /debug/pprof/trace", pprof.Trace)
	started := time.Now()
	mux.HandleFunc("GET /debug/agent/stats", func(w http.ResponseWriter, r *http.Request) {
		var memory runtime.MemStats
		runtime.ReadMemStats(&memory)
		var usage syscall.Rusage
		problems := map[string]string{}
		if err := syscall.Getrusage(syscall.RUSAGE_SELF, &usage); err != nil {
			problems["rusage"] = err.Error()
		}
		// Linux proc counters are cumulative. Delta two snapshots for interval I/O;
		// file lengths are not bytes written and include reusable SQLite WAL space.
		ioCounters := map[string]uint64{}
		if raw, err := os.ReadFile("/proc/self/io"); err != nil {
			problems["proc_io"] = err.Error()
		} else {
			for _, line := range strings.Split(string(raw), "\n") {
				fields := strings.Fields(line)
				if len(fields) == 2 {
					value, err := strconv.ParseUint(fields[1], 10, 64)
					if err == nil {
						ioCounters[strings.TrimSuffix(fields[0], ":")] = value
					}
				}
			}
		}
		status, err := os.ReadFile("/proc/self/status")
		if err != nil {
			problems["proc_status"] = err.Error()
		}
		files := map[string]int64{}
		for _, path := range paths {
			for _, suffix := range []string{"", "-wal", "-shm"} {
				name := path + suffix
				if info, err := os.Stat(name); err == nil {
					files[name] = info.Size()
				} else if !errors.Is(err, os.ErrNotExist) {
					problems[name] = err.Error()
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"at": time.Now().UTC(), "profile_uptime_seconds": time.Since(started).Seconds(),
			"kind": kind, "pid": os.Getpid(), "go_version": runtime.Version(),
			"telemetry_interval_seconds": interval.Seconds(),
			"goroutines":                 runtime.NumGoroutine(), "gomaxprocs": runtime.GOMAXPROCS(0),
			"mem_profile_rate": runtime.MemProfileRate, "mem_stats": memory,
			"cpu_user_seconds":   float64(usage.Utime.Sec) + float64(usage.Utime.Usec)/1e6,
			"cpu_system_seconds": float64(usage.Stime.Sec) + float64(usage.Stime.Usec)/1e6,
			"process_io":         ioCounters, "proc_status": string(status), "file_bytes": files,
			"errors": problems,
		})
	})
	return mux
}
