package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/pprof"
	"syscall"
	"time"

	awgproto "laz/generated/nodeproto/amnezia"
	hyproto "laz/generated/nodeproto/hysteria"
	masqueproto "laz/generated/nodeproto/masque"
	agent "laz/internal/agent/common"
	"laz/internal/agent/store"
	"laz/internal/common/queue"
	"laz/internal/common/util"

	"google.golang.org/grpc"
)

var offlineState = flag.String("offline-state-dir", "/state", "isolated offline agent database directory")
var offlineSteps = flag.Int("offline-observations", 40320, "30-second traffic observations (40320 = 14 days)")
var offlineConnections = flag.Int("offline-connections", 150, "required fixture connections for selected node")
var offlineTimeout = flag.Duration("offline-timeout", 30*time.Minute, "maximum drain duration")
var offlinePoll = flag.Duration("offline-poll", 5*time.Second, "drain progress sampling interval")
var offlineCPUProfile = flag.String("offline-cpuprofile", "", "optional local CPU profile output")

const offlineInvocation = "11111111111141118111111111111111"

// Embedding preserves optional batch, scheduling and wakeup interfaces on both versions.
type offlineStore struct{ *store.DB }

func (*offlineStore) ObserveRuntime(context.Context, util.UUID, string, int64) error { return nil }
func (*offlineStore) ObserveRuntimeInterval(context.Context, util.UUID, string, int64, time.Duration) error {
	return nil
}
func (*offlineStore) ObserveTraffic(context.Context, store.TrafficSnapshot) error { return nil }

type offlineDelegate[C agent.ServerConfigCommand, S agent.ServerMessage[C]] struct {
	delegate[C, S]
}

func (*offlineDelegate[C, S]) CollectTelemetry(context.Context) agent.TelemetrySnapshot {
	return agent.TelemetrySnapshot{}
}
func (*offlineDelegate[C, S]) RuntimeStatus(context.Context) (string, error) { return "", nil }
func (*offlineDelegate[C, S]) SyncCredentials(context.Context, agent.SyncRequest) (int64, error) {
	return 0, nil
}

type offlineACKs struct{ db *sql.DB }

func (a *offlineACKs) counts(ctx context.Context) (map[string]int64, error) {
	return offlineCounts(ctx, a.db, "select type,count(*) from transport_outbox_messages where status='acked' group by type")
}

type offlineMeter struct {
	start        time.Time
	user, system float64
}

func offlineCPU() (float64, float64, error) {
	var r syscall.Rusage
	err := syscall.Getrusage(syscall.RUSAGE_SELF, &r)
	return float64(r.Utime.Sec) + float64(r.Utime.Usec)/1e6, float64(r.Stime.Sec) + float64(r.Stime.Usec)/1e6, err
}

func newOfflineMeter() (offlineMeter, error) {
	u, s, err := offlineCPU()
	return offlineMeter{time.Now(), u, s}, err
}

func offlineCounts(ctx context.Context, db *sql.DB, query string) (map[string]int64, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var key string
		var n int64
		if err := rows.Scan(&key, &n); err != nil {
			return nil, err
		}
		out[key] = n
	}
	return out, rows.Err()
}

func offlineSQL(path string) (*sql.DB, error) {
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path)+"?mode=rw&_pragma=busy_timeout(10000)")
	if err == nil {
		db.SetMaxOpenConns(1)
	}
	return db, err
}

func (m offlineMeter) report(ctx context.Context, phase string, state, transport *sql.DB, paths []string, acks *offlineACKs) (map[string]int64, map[string]int64, error) {
	var source map[string]int64
	var err error
	if phase == "draining" {
		// Count a covering index, avoiding payload-sized table rows on every poll.
		var total int64
		err = state.QueryRowContext(ctx, "select count(*) from telemetry_reports indexed by telemetry_reports_expiry").Scan(&total)
		source = map[string]int64{}
		if total != 0 {
			source["total"] = total
		}
	} else {
		source, err = offlineCounts(ctx, state, "select type,count(*) from telemetry_reports group by type")
	}
	if err != nil {
		return nil, nil, err
	}
	outbox, err := offlineCounts(ctx, transport, "select status,count(*) from transport_outbox_messages group by status")
	if err != nil {
		return nil, nil, err
	}
	files := map[string]int64{}
	for _, path := range paths {
		for _, suffix := range []string{"", "-wal", "-shm"} {
			info, err := os.Stat(path + suffix)
			if errors.Is(err, os.ErrNotExist) {
				files[path+suffix] = 0
				continue
			}
			if err != nil {
				return nil, nil, err
			}
			files[path+suffix] = info.Size()
		}
	}
	u, s, err := offlineCPU()
	if err != nil {
		return nil, nil, err
	}
	counts, err := acks.counts(ctx)
	if err != nil {
		return nil, nil, err
	}
	err = json.NewEncoder(os.Stdout).Encode(map[string]any{
		"phase": phase, "at": time.Now().UTC(), "elapsed_seconds": time.Since(m.start).Seconds(),
		"cpu_user_seconds": u - m.user, "cpu_system_seconds": s - m.system,
		"source_rows": source, "outbox_status_rows": outbox, "file_bytes": files,
		"persisted_acks": counts,
	})
	return source, outbox, err
}

func seedOffline(ctx context.Context, st *store.DB, connections []connection, steps int, end time.Time) error {
	start := end.Add(-time.Duration(steps) * 30 * time.Second)
	records := make([]store.UsageRecord, len(connections))
	for i, c := range connections {
		records[i].ConnectionID = c.ID
	}
	// Zero baseline establishes a true 30-second first interval without a report.
	if err := st.ObserveTraffic(ctx, store.TrafficSnapshot{InvocationID: offlineInvocation, CollectedMS: start.UnixMilli(), Records: records}); err != nil {
		return err
	}
	run := util.New()
	for tick := 0; tick <= steps*3; tick++ {
		at := start.Add(time.Duration(tick) * 10 * time.Second).UnixMilli()
		if tick%2 == 0 {
			if err := st.ObserveRuntime(ctx, run, "active", at); err != nil {
				return err
			}
		}
		if tick > 0 && tick%3 == 0 {
			for i := range records {
				records[i].RXBytes += 65536
				records[i].TXBytes += 1048576
			}
			if err := st.ObserveTraffic(ctx, store.TrafficSnapshot{InvocationID: offlineInvocation, CollectedMS: at, Records: records}); err != nil {
				return err
			}
		}
	}
	return nil
}

func runOffline(mode, kind, root, profileAddr string) error {
	if kind != "hysteria" && kind != "amnezia" && kind != "masque" {
		return errors.New("invalid offline kind")
	}
	if *offlineSteps <= 0 || *offlineSteps%2 != 0 || *offlineConnections <= 0 || *offlinePoll <= 0 || *offlineTimeout <= 0 {
		return errors.New("positive options and an even observation count are required")
	}
	if *offlineTimeout >= time.Hour {
		return errors.New("offline-timeout must be below the one-hour ACK retention")
	}
	cfg := agent.Config{}
	if err := agent.LoadYAMLFile(filepath.Join(root, kind, "agent.yaml"), &cfg); err != nil {
		return err
	}
	cfg.MTLS = agent.MTLS{CAFile: filepath.Join(root, kind, "server.crt"), CertFile: filepath.Join(root, kind, "node.crt"), KeyFile: filepath.Join(root, kind, "node.key")}
	paths := []string{filepath.Join(*offlineState, "state.db"), filepath.Join(*offlineState, "transport.db")}
	cfg.StatePath, cfg.TransportPath = paths[0], paths[1]
	if mode == "offline-seed" {
		for _, path := range paths {
			if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("seed requires absent database: %s", path)
			}
		}
		if err := os.MkdirAll(*offlineState, 0700); err != nil {
			return err
		}
	} else {
		for _, path := range paths {
			if _, err := os.Stat(path); err != nil {
				return err
			}
		}
	}
	st, err := store.Open(paths[0])
	if err != nil {
		return err
	}
	defer st.Close()
	tr, err := queue.OpenSQLite(paths[1])
	if err != nil {
		return err
	}
	defer tr.Close()
	sdb, err := offlineSQL(paths[0])
	if err != nil {
		return err
	}
	defer sdb.Close()
	tdb, err := offlineSQL(paths[1])
	if err != nil {
		return err
	}
	defer tdb.Close()
	raw, err := os.ReadFile(filepath.Join(root, "connections.json"))
	if err != nil {
		return err
	}
	var all, selected []connection
	if err := json.Unmarshal(raw, &all); err != nil {
		return err
	}
	for _, c := range all {
		if c.Node == cfg.NodeID {
			selected = append(selected, c)
		}
	}
	if len(selected) != *offlineConnections {
		return fmt.Errorf("fixture has %d connections, expected %d", len(selected), *offlineConnections)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	for _, c := range selected {
		if mode == "offline-seed" {
			if err := st.UpsertAuthUser(ctx, store.AuthUser{ConnectionID: c.ID, NativeAuthID: c.Native, NativeMeta: json.RawMessage("{}")}); err != nil {
				return err
			}
		} else {
			u, err := st.GetAuthUserByConnectionID(ctx, c.ID)
			if err != nil {
				return err
			}
			if u.NativeAuthID != c.Native {
				return errors.New("auth fixture mismatch")
			}
		}
	}
	stop, err := startAgentProfile(profileAddr, kind, 30*time.Second, paths...)
	if err != nil {
		return err
	}
	defer stop()
	meter, err := newOfflineMeter()
	if err != nil {
		return err
	}
	acks := &offlineACKs{db: tdb}
	if mode == "offline-seed" {
		stopProfile, err := offlineStartCPUProfile()
		if err != nil {
			return err
		}
		defer stopProfile()
		meter, err = newOfflineMeter()
		if err != nil {
			return err
		}
		if err := seedOffline(ctx, st, selected, *offlineSteps, time.Now().Truncate(time.Second)); err != nil {
			return err
		}
		_, outbox, err := meter.report(ctx, "seeded", sdb, tdb, paths, acks)
		if err != nil {
			return err
		}
		if len(outbox) != 0 {
			return errors.New("seed unexpectedly populated outbox")
		}
		return nil
	}
	expected, outbox, err := meter.report(ctx, "before_retention_guard", sdb, tdb, paths, acks)
	if err != nil {
		return err
	}
	if len(expected) == 0 || len(outbox) != 0 {
		return errors.New("drain requires seeded source and empty outbox")
	}
	// Diagnostic retention guard: preserve historical payload intervals, only renew source expiry.
	if _, err := sdb.ExecContext(ctx, "update telemetry_reports set observed_ms=?", time.Now().UnixMilli()); err != nil {
		return err
	}
	var busy, logPages, checkpointed int
	if err := sdb.QueryRowContext(ctx, "pragma wal_checkpoint(TRUNCATE)").Scan(&busy, &logPages, &checkpointed); err != nil {
		return err
	}
	if busy != 0 {
		return errors.New("retention guard checkpoint is busy")
	}
	stopProfile, err := offlineStartCPUProfile()
	if err != nil {
		return err
	}
	defer stopProfile()
	// Delivery measurements exclude diagnostic counting and the retention rewrite.
	meter, err = newOfflineMeter()
	if err != nil {
		return err
	}
	ctx, timeout := context.WithTimeout(ctx, *offlineTimeout)
	defer timeout()
	pc := agent.ProcessorConfig{Identity: cfg.Identity(), AgentVersion: "loadtest-offline", ProtocolVersion: "agent-grpc-v1", ReadInvocation: func(context.Context, string) (string, error) { return offlineInvocation, nil }, TelemetryInterval: 30 * time.Second, HeartbeatInterval: 20 * time.Second, CredentialSyncInterval: 30 * time.Second, ReconnectMinBackoff: time.Second, ReconnectMaxBackoff: 5 * time.Minute}
	pc.AgentSettings = cfg.AgentSettings.Value
	state := &offlineStore{st}
	var run func(context.Context) error
	if kind == "hysteria" {
		client := agent.NewProtocolClient[*hyproto.EditServerConfig, *hyproto.AuthManifestResponse, *hyproto.ServerMessage](cfg.Identity(), cfg, pc.AgentVersion, pc.ProtocolVersion, tr)
		d := &offlineDelegate[*hyproto.EditServerConfig, *hyproto.ServerMessage]{}
		d.open = func(ctx context.Context, c grpc.ClientConnInterface) (agent.Stream[*hyproto.ServerMessage], error) {
			return hyproto.NewAgentClient(c).Connect(ctx)
		}
		run = agent.NewProcessor(pc, client, d, state, tr).Run
	} else if kind == "masque" {
		pc.ProtocolVersion = "masque-agent-grpc-v1"
		client := agent.NewProtocolClient[*masqueproto.EditServerConfig, *masqueproto.AuthManifestResponse, *masqueproto.ServerMessage](cfg.Identity(), cfg, pc.AgentVersion, pc.ProtocolVersion, tr)
		d := &offlineDelegate[*masqueproto.EditServerConfig, *masqueproto.ServerMessage]{}
		d.open = func(ctx context.Context, c grpc.ClientConnInterface) (agent.Stream[*masqueproto.ServerMessage], error) {
			return masqueproto.NewAgentClient(c).Connect(ctx)
		}
		run = agent.NewProcessor(pc, client, d, state, tr).Run
	} else {
		pc.ProtocolVersion = "amnezia-agent-grpc-v1"
		client := agent.NewProtocolClient[*awgproto.EditServerConfig, *awgproto.AuthManifestResponse, *awgproto.ServerMessage](cfg.Identity(), cfg, pc.AgentVersion, pc.ProtocolVersion, tr)
		d := &offlineDelegate[*awgproto.EditServerConfig, *awgproto.ServerMessage]{}
		d.open = func(ctx context.Context, c grpc.ClientConnInterface) (agent.Stream[*awgproto.ServerMessage], error) {
			return awgproto.NewAgentClient(c).Connect(ctx)
		}
		run = agent.NewProcessor(pc, client, d, state, tr).Run
	}
	runCtx, stopRun := context.WithCancel(ctx)
	done := make(chan struct{})
	var runErr error
	go func() { runErr = run(runCtx); close(done) }()
	defer func() { stopRun(); <-done }()
	ticker := time.NewTicker(*offlinePoll)
	defer ticker.Stop()
	for {
		select {
		case <-done:
			return fmt.Errorf("processor stopped before drain completed: %v", runErr)
		case <-ctx.Done():
			_, _, _ = meter.report(context.Background(), "interrupted", sdb, tdb, paths, acks)
			return ctx.Err()
		case <-ticker.C:
			source, pending, err := meter.report(ctx, "draining", sdb, tdb, paths, acks)
			if err != nil {
				return err
			}
			if len(source) != 0 || pending[string(queue.StatusPending)] != 0 || pending[string(queue.StatusInFlight)] != 0 {
				continue
			}
			counts, err := acks.counts(ctx)
			if err != nil {
				return err
			}
			for typ, n := range expected {
				if counts[typ] != n {
					return fmt.Errorf("ACK mismatch for %s: got %d want %d", typ, counts[typ], n)
				}
			}
			_, _, err = meter.report(ctx, "drained", sdb, tdb, paths, acks)
			return err
		}
	}
}

func offlineStartCPUProfile() (func(), error) {
	if *offlineCPUProfile == "" {
		return func() {}, nil
	}
	f, err := os.Create(*offlineCPUProfile)
	if err != nil {
		return nil, err
	}
	if err := pprof.StartCPUProfile(f); err != nil {
		f.Close()
		return nil, err
	}
	return func() { pprof.StopCPUProfile(); f.Close() }, nil
}
