package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	digest "laz/internal/common/digest"
	"laz/internal/server/storage/securequeue"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	amneziaproto "laz/generated/nodeproto/amnezia"
	hysteriaproto "laz/generated/nodeproto/hysteria"
	masqueproto "laz/generated/nodeproto/masque"
	shoesproto "laz/generated/nodeproto/shoes"
	transportstore "laz/internal/common/queue"

	"laz/internal/common/diagnostics"
	"laz/internal/server"
	adminsvc "laz/internal/server/admin"
	agentcommon "laz/internal/server/agent/common"
	"laz/internal/server/common/config"
	"laz/internal/server/common/encryption"
	"laz/internal/server/common/model"
	"laz/internal/server/common/problems"
	"laz/internal/server/common/tasks"
	httpx "laz/internal/server/common/web"
	store "laz/internal/server/storage"
	transportdb "laz/internal/server/storage/transport"

	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials"
)

var version = "dev"

func main() {
	diagnostics.ConfigureLogging()
	if len(os.Args) > 1 && os.Args[1] == "admin" {
		if err := runAdminCLI(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	showVersion := flag.Bool("version", false, "Print version and exit")
	bootstrapExportSupported := flag.Bool("bootstrap-export-supported", false, "Print supported local bootstrap export contract and exit")
	initialSettingsSupported := flag.Bool("initial-settings-supported", false, "Print supported initial settings contract and exit")
	flag.Parse()
	if *initialSettingsSupported {
		fmt.Println("file-v1")
		return
	}
	if *bootstrapExportSupported {
		fmt.Println("file-v1")
		return
	}
	if *showVersion {
		fmt.Println(version)
		return
	}
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, cfg); err != nil {
		log.Printf("server stopped with error: %v", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, cfg config.Config) error {
	startedAt := time.Now()
	proxyMiddleware, err := httpx.TrustedProxy(cfg.TrustedProxyCIDRs)
	if err != nil {
		return fmt.Errorf("LAZ_TRUSTED_PROXY_CIDRS: %w", err)
	}
	if _, err := encryption.ParseKey(cfg.SecretKey); err != nil {
		return fmt.Errorf("LAZ_SECRET_KEY: %w", err)
	}
	if cfg.Storage != "postgres" && cfg.Storage != "postgresql" {
		if cfg.DataPath != "" {
			if err := os.MkdirAll(filepath.Dir(cfg.DataPath), 0o700); err != nil {
				return fmt.Errorf("create data dir: %w", err)
			}
		}
		if cfg.AuthDataPath != "" {
			if err := os.MkdirAll(filepath.Dir(cfg.AuthDataPath), 0o700); err != nil {
				return fmt.Errorf("create auth data dir: %w", err)
			}
		}
	}

	st, err := openStore(cfg)
	if err != nil {
		return fmt.Errorf("open store: %w", err)
	}
	defer func() {
		_ = st.Close()
	}()
	if err := initializeApplicationSettings(st, cfg.InitialSettingsFile); err != nil {
		return err
	}
	transportSQL, err := openTransportStore(cfg)
	if err != nil {
		return fmt.Errorf("open transport store: %w", err)
	}
	transportClosed := false
	defer func() {
		if !transportClosed {
			_ = transportSQL.Close()
		}
	}()
	eventStore, err := transportdb.New(transportSQL, cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("open server transport store: %w", err)
	}
	transport, err := securequeue.WrapSecrets(transportSQL, cfg.SecretKey)
	if err != nil {
		return fmt.Errorf("wrap transport secrets: %w", err)
	}
	defer func() {
		_ = transport.Close()
		transportClosed = true
	}()

	if err := transport.ResetProcessing(ctx); err != nil {
		return fmt.Errorf("reset interrupted message processing: %w", err)
	}

	backgroundTasks := tasks.New()
	ctx = tasks.WithRegistry(ctx, backgroundTasks)
	srv, err := server.New(server.Config{
		SystemInfo:    systemInfo(cfg, startedAt),
		PublicBaseURL: cfg.PublicBaseURL, AgentGRPCTarget: cfg.AgentGRPCTarget,
		AgentDownloadBase: cfg.AgentDownloadBase, ShoesReleaseBase: cfg.ShoesReleaseBase, WebPrefix: cfg.WebPrefix, SecretKey: cfg.SecretKey,
	}, server.Dependencies{Store: st, Transport: transport, Events: eventStore, Completer: eventStore, Tasks: backgroundTasks})
	if err != nil {
		return fmt.Errorf("create server: %w", err)
	}
	srv.SetRateLimits(cfg.RateLimits())
	srv.SetAppName(cfg.Name)
	if cfg.AgentGRPCCertFile != "" {
		raw, err := os.ReadFile(cfg.AgentGRPCCertFile)
		if err != nil {
			return fmt.Errorf("read agent grpc cert: %w", err)
		}
		srv.SetProvisioningAgentServerCertPEM(string(raw))
	}
	if cfg.BlankPagePath != "" {
		raw, err := os.ReadFile(cfg.BlankPagePath)
		if err != nil {
			return fmt.Errorf("read blank page: %w", err)
		}
		srv.SetBlankPageHTML(string(raw))
	}
	srv.ConfigureApplicationSettings()
	var agentServer *grpc.Server
	var agentListener net.Listener
	if cfg.AgentGRPCAddr != "" {
		agentServer, agentListener, err = newAgentGRPC(cfg, srv)
		if err != nil {
			return err
		}
		defer agentListener.Close()
	}
	httpServer := newHTTPServer(cfg.Addr, proxyMiddleware(srv.Routes()))
	localServer, localListener, err := newAdminControl(cfg, st)
	if err != nil {
		return fmt.Errorf("admin control: %w", err)
	}
	defer localListener.Close()
	log.Printf("laz listening on %s", cfg.Addr)
	return serve(ctx, httpServer, agentServer, agentListener,
		func(ctx context.Context) {
			stop := context.AfterFunc(ctx, func() { _ = localServer.Close() })
			defer stop()
			if err := localServer.Serve(localListener); err != nil && !errors.Is(err, http.ErrServerClosed) {
				log.Printf("admin control stopped: %v", err)
			}
		},
		func(ctx context.Context) { cleanupTelemetry(ctx, st, eventStore) },
		func(ctx context.Context) { cleanupAuthHistory(ctx, st, eventStore) },
		func(ctx context.Context) { adminsvc.MonitorProblems(ctx, st, eventStore) },
		func(ctx context.Context) { <-srv.RunWorkers(ctx) },
		func(ctx context.Context) {
			cleanupServerEvents(ctx, eventStore, transport)
		},
	)
}

// Keep writes unbounded here: SSE handlers manage their own write deadlines.
func newHTTPServer(addr string, handler http.Handler) *http.Server {
	return &http.Server{Addr: addr, Handler: handler,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second,
		IdleTimeout: time.Minute,
	}
}

func serve(ctx context.Context, httpServer *http.Server, agentServer *grpc.Server, agentListener net.Listener, background ...func(context.Context)) error {
	group, ctx := errgroup.WithContext(ctx)
	// Cancels long-lived HTTP handlers (including SSE) before draining connections.
	httpServer.BaseContext = func(net.Listener) context.Context { return ctx }
	group.Go(func() error {
		err := httpServer.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	})
	if agentServer != nil {
		group.Go(func() error {
			err := agentServer.Serve(agentListener)
			if errors.Is(err, grpc.ErrServerStopped) {
				return nil
			}
			return err
		})
	}
	for _, task := range background {
		group.Go(func() error { task(ctx); return nil })
	}
	group.Go(func() error {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		var shutdown errgroup.Group
		shutdown.Go(func() error {
			if err := httpServer.Shutdown(shutdownCtx); err != nil {
				_ = httpServer.Close()
				return fmt.Errorf("HTTP shutdown: %w", err)
			}
			return nil
		})
		if agentServer != nil {
			shutdown.Go(func() error {
				done := make(chan struct{})
				go func() { agentServer.GracefulStop(); close(done) }()
				select {
				case <-done:
				case <-shutdownCtx.Done():
					agentServer.Stop()
					<-done
				}
				return nil
			})
		}
		return shutdown.Wait()
	})
	return group.Wait()
}

func cleanupTelemetry(ctx context.Context, st telemetryMaintenanceStore, journals ...problems.Store) {
	tracker := tasks.FromContext(ctx)
	var journal problems.Store
	if len(journals) > 0 {
		journal = journals[0]
	}
	var nextAggregation, nextCleanup time.Time
	for ctx.Err() == nil {
		if !time.Now().Before(nextAggregation) {
			tracker.Begin(tasks.Aggregation)
			n, err := st.AggregateTelemetryBatch(ctx, time.Now())
			tracker.End(tasks.Aggregation, err)
			problems.Task(ctx, journal, "telemetry_aggregation", err)
			nextAggregation = time.Now().Add(telemetryMaintenanceDelay(n, err))
			tracker.Schedule(tasks.Aggregation, nextAggregation)
			if err != nil && ctx.Err() == nil {
				log.Printf("telemetry aggregation: %v", err)
			}
		}
		if ctx.Err() != nil {
			return
		}
		if !time.Now().Before(nextCleanup) {
			tracker.Begin(tasks.TelemetryCleanup)
			n, err := st.CleanupTelemetryBatch(ctx, time.Now())
			tracker.End(tasks.TelemetryCleanup, err)
			problems.Task(ctx, journal, "telemetry_cleanup", err)
			nextCleanup = time.Now().Add(telemetryMaintenanceDelay(n, err))
			tracker.Schedule(tasks.TelemetryCleanup, nextCleanup)
			if err != nil && ctx.Err() == nil {
				log.Printf("telemetry cleanup: %v", err)
			}
		}
		delay := min(time.Until(nextAggregation), time.Until(nextCleanup))
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func telemetryMaintenanceDelay(n int, err error) time.Duration {
	if err != nil {
		return time.Minute
	}
	if n > 0 {
		return 100 * time.Millisecond
	}
	return time.Hour
}

func cleanupServerEvents(ctx context.Context, events *transportdb.Store, transport transportstore.Store) {
	tracker := tasks.FromContext(ctx)
	run := func(id tasks.ID, work func() error) error {
		tracker.Begin(id)
		err := work()
		tracker.End(id, err)
		return err
	}
	for ctx.Err() == nil {
		delay := 15 * time.Minute
		if err := run(tasks.OperationCleanup, func() error { return events.CleanupOperations(ctx, model.OperationJournalRetention) }); err != nil {
			problems.Task(ctx, events, "operation_cleanup", err)
			log.Printf("operation cleanup: %v", err)
			delay = time.Minute
		} else if err := run(tasks.TransportCleanup, func() error { return transport.Cleanup(ctx, transportstore.DefaultCleanupPolicy()) }); err != nil {
			problems.Task(ctx, events, "operation_cleanup", nil)
			problems.Task(ctx, events, "transport_cleanup", err)
			log.Printf("transport cleanup: %v", err)
			delay = time.Minute
		} else {
			problems.Task(ctx, events, "operation_cleanup", nil)
			problems.Task(ctx, events, "transport_cleanup", nil)
		}
		if err := run(tasks.EventCleanup, func() error { return events.Cleanup(ctx, transportdb.DefaultCleanupPolicy()) }); err != nil {
			problems.Task(ctx, events, "event_cleanup", err)
			log.Printf("event cleanup: %v", err)
			delay = time.Minute
		} else {
			problems.Task(ctx, events, "event_cleanup", nil)
		}
		problems.Task(ctx, events, "problem_cleanup", run(tasks.ProblemCleanup, func() error { return events.CleanupProblems(ctx, time.Now()) }))
		for _, id := range []tasks.ID{tasks.OperationCleanup, tasks.TransportCleanup, tasks.EventCleanup, tasks.ProblemCleanup} {
			tracker.Schedule(id, time.Now().Add(delay))
		}
		// Process expired operations before deleting their transport messages.
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

func openTransportStore(cfg config.Config) (*transportstore.SQLStore, error) {
	switch cfg.Storage {
	case "postgres", "postgresql":
		databaseURL := cfg.TransportDatabaseURL
		if databaseURL == "" {
			databaseURL = cfg.DatabaseURL
		}
		if databaseURL == "" {
			return nil, os.ErrInvalid
		}
		return transportstore.OpenPostgres(databaseURL)
	}
	return transportstore.OpenSQLite(transportSQLitePath(cfg))
}

func transportSQLitePath(cfg config.Config) string {
	path := cfg.TransportDataPath
	if path == "" {
		if cfg.DataPath != "" {
			path = filepath.Join(filepath.Dir(cfg.DataPath), "laz.transport.db")
		} else {
			path = "./data/laz.transport.db"
		}
	}
	return path
}

func systemInfo(cfg config.Config, startedAt time.Time) adminsvc.SystemInfo {
	targets := []adminsvc.DatabaseTarget{{Role: "main", Address: cfg.DataPath}, {Role: "auth", Address: cfg.AuthDataPath}, {Role: "transport", Address: transportSQLitePath(cfg)}}
	if cfg.Storage == "postgres" || cfg.Storage == "postgresql" {
		transportURL := cfg.TransportDatabaseURL
		if transportURL == "" {
			transportURL = cfg.DatabaseURL
		}
		targets = []adminsvc.DatabaseTarget{{Role: "main", Address: cfg.DatabaseURL}, {Role: "auth", Address: cfg.AuthDatabaseURL}, {Role: "transport", Address: transportURL}}
	}
	return adminsvc.SystemInfo{Version: version, StartedAt: startedAt, Backend: cfg.Storage, Databases: targets}
}

func newAgentGRPC(cfg config.Config, srv *server.Server) (*grpc.Server, net.Listener, error) {
	if cfg.AgentGRPCMaxConnections <= 0 {
		return nil, nil, fmt.Errorf("LAZ_AGENT_GRPC_MAX_CONNECTIONS must be positive")
	}
	tlsConfig, err := agentGRPCTLSConfig(cfg, srv.AgentInstallationStore())
	if err != nil {
		return nil, nil, fmt.Errorf("agent grpc tls config: %w", err)
	}
	listener, err := net.Listen("tcp", cfg.AgentGRPCAddr)
	if err != nil {
		return nil, nil, fmt.Errorf("agent grpc listen: %w", err)
	}
	limited, err := agentcommon.LimitGRPCConnections(listener, cfg.AgentGRPCMaxConnections)
	if err != nil {
		_ = listener.Close()
		return nil, nil, err
	}
	options := append(agentcommon.GRPCResourceOptions(), grpc.Creds(credentials.NewTLS(tlsConfig)))
	grpcServer := grpc.NewServer(options...)
	hysteriaproto.RegisterAgentServer(grpcServer, srv.HysteriaAgent())
	shoesproto.RegisterAgentServer(grpcServer, srv.ShoesAgent())
	masqueproto.RegisterAgentServer(grpcServer, srv.MasqueAgent())
	amneziaproto.RegisterAgentServer(grpcServer, srv.AmneziaAgent())
	log.Printf("laz agent grpc listening on %s", cfg.AgentGRPCAddr)
	return grpcServer, limited, nil
}

type agentInstallationStore interface {
	GetActiveAgentInstallationByCertificateFingerprint(fingerprint digest.SHA256) (model.AgentInstallation, error)
}

func agentGRPCTLSConfig(cfg config.Config, installations agentInstallationStore) (*tls.Config, error) {
	cert, err := tls.LoadX509KeyPair(cfg.AgentGRPCCertFile, cfg.AgentGRPCKeyFile)
	if err != nil {
		return nil, err
	}
	if installations == nil {
		return nil, fmt.Errorf("agent installation store is required")
	}
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
		ClientAuth:   tls.RequireAnyClientCert,
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) != 1 {
				return fmt.Errorf("agent must present exactly one leaf certificate")
			}
			leaf, err := x509.ParseCertificate(rawCerts[0])
			if err != nil {
				return err
			}
			if leaf.IsCA || !leaf.NotBefore.Before(time.Now()) || !leaf.NotAfter.After(time.Now()) {
				return fmt.Errorf("agent certificate is not currently valid")
			}
			hasClientAuth := false
			for _, usage := range leaf.ExtKeyUsage {
				if usage == x509.ExtKeyUsageClientAuth {
					hasClientAuth = true
					break
				}
			}
			if !hasClientAuth {
				return fmt.Errorf("agent certificate lacks client authentication usage")
			}
			fingerprint := digest.Sum256(leaf.Raw)
			if _, err := installations.GetActiveAgentInstallationByCertificateFingerprint(fingerprint); err != nil {
				return fmt.Errorf("unknown, revoked, or inactive agent certificate")
			}
			return nil
		},
	}, nil
}

func openStore(cfg config.Config) (*store.SecureStore, error) {
	var st *store.SQLStore
	var err error
	switch cfg.Storage {
	case "sqlite":
		if cfg.AuthDataPath == "" {
			return nil, fmt.Errorf("LAZ_AUTH_DATA is required: auth storage must use a separate SQLite database")
		}
		st, err = store.OpenSQLiteWithAuth(cfg.DataPath, cfg.AuthDataPath)
	case "postgres", "postgresql":
		if cfg.DatabaseURL == "" {
			return nil, os.ErrInvalid
		}
		if cfg.AuthDatabaseURL == "" {
			return nil, fmt.Errorf("LAZ_AUTH_DATABASE_URL is required: auth storage must use a separate PostgreSQL database")
		}
		st, err = store.OpenPostgresWithAuth(cfg.DatabaseURL, cfg.AuthDatabaseURL)
	default:
		return nil, os.ErrInvalid
	}
	if err != nil {
		return nil, err
	}
	if err := st.InitializeTelemetry(cfg.Timezone); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("telemetry timezone: %w", err)
	}
	wrapped, err := store.WrapSecrets(st, cfg.SecretKey)
	if err != nil {
		_ = st.Close()
		return nil, err
	}
	if err = wrapped.InitializeSubscriptionCodes(); err != nil {
		_ = st.Close()
		return nil, fmt.Errorf("initialize subscription codes: %w", err)
	}
	return wrapped, nil
}
