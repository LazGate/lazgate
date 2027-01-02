package common

import (
	"context"
	"errors"
	"laz/internal/agent/common/command"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	commonproto "laz/generated/nodeproto/agentcommon"
	agentstore "laz/internal/agent/store"
	"laz/internal/common/backoff"
	protocol "laz/internal/common/protocol"
	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"

	"golang.org/x/sync/errgroup"
	"google.golang.org/grpc"
)

type SyncTrigger string

const (
	SyncConnected SyncTrigger = "connected"
	SyncPeriodic  SyncTrigger = "periodic"
	SyncRefresh   SyncTrigger = "auth_refresh"
)

type SyncRequest struct {
	Trigger SyncTrigger
	Refresh *commonproto.AuthRefresh
}

type ProcessorConfig struct {
	CounterIdentityFromTelemetry bool
	CertificateObservation       func() *commonproto.CertificateObservation
	AgentSettings                *commonproto.AgentSettings
	ServiceName                  string
	ReadInvocation               func(context.Context, string) (string, error)
	Identity                     Identity
	AgentVersion                 string
	ProtocolVersion              string
	CredentialSyncInterval       time.Duration
	TelemetryInterval            time.Duration
	HeartbeatInterval            time.Duration
	ReconnectMinBackoff          time.Duration
	ReconnectMaxBackoff          time.Duration
}

type StateStore interface {
	ObserveTraffic(context.Context, agentstore.TrafficSnapshot) error
	ObserveRuntime(context.Context, util.UUID, string, int64) error
	ListTelemetryReports(context.Context, int64, int) ([]agentstore.TelemetryReport, error)
	DeferTelemetryRepair(context.Context, util.UUID, int64) error
	DeleteTelemetryReport(context.Context, util.UUID) error
	CleanupTelemetry(context.Context, int64) error
}

type StreamClient[C ServerConfigCommand, S ServerMessage[C]] interface {
	IsConnected() bool
	SendVPNState(context.Context, util.UUID, *commonproto.VPNState) (*commonproto.UsageAck, error)
	Run(context.Context, GRPCDelegate[C, S]) error
	SendHeartbeat(context.Context, *commonproto.Heartbeat) error
	SendOnline(context.Context, *commonproto.OnlineReport) error
	SendUsageBatch(context.Context, util.UUID, *commonproto.UsageBatch) (*commonproto.UsageAck, error)
}

type ProcessorDelegate[C ServerConfigCommand, S ServerMessage[C]] interface {
	OpenStream(context.Context, grpc.ClientConnInterface) (Stream[S], error)
	SyncCredentials(context.Context, SyncRequest) (int64, error)
	CollectTelemetry(context.Context) TelemetrySnapshot
	RuntimeStatus(context.Context) (string, error)
	ApplyServerConfig(context.Context, C) *commonproto.ServerConfigApplyResult
	ExecuteRuntimeCommand(context.Context, *commonproto.RuntimeCommand) *commonproto.RuntimeCommandResult
}

type Processor[C ServerConfigCommand, S ServerMessage[C]] struct {
	maintenance        atomic.Bool
	settings           atomic.Pointer[commonproto.AgentSettings]
	settingsMu         sync.Mutex
	telemetryChanged   chan struct{}
	heartbeatChanged   chan struct{}
	cfg                ProcessorConfig
	client             StreamClient[C, S]
	delegate           ProcessorDelegate[C, S]
	state              StateStore
	transport          transportstore.Store
	usage              *usageQueue
	runID              util.UUID
	logger             *slog.Logger
	transportCleanupAt time.Time

	backoff      *backoff.Backoff
	syncMu       sync.Mutex
	trafficMu    sync.Mutex
	syncNow      chan syncInvocation
	heartbeatNow chan struct{}
	usageNow     chan struct{}
}

type syncInvocation struct {
	ctx     context.Context
	request SyncRequest
}

func NewProcessor[C ServerConfigCommand, S ServerMessage[C]](
	cfg ProcessorConfig,
	client StreamClient[C, S],
	delegate ProcessorDelegate[C, S],
	state StateStore,
	transport transportstore.Store,
) *Processor[C, S] {
	cfg = normalizeConfig(cfg)
	return &Processor[C, S]{
		cfg:              cfg,
		telemetryChanged: make(chan struct{}, 1), heartbeatChanged: make(chan struct{}, 1),
		runID:        util.New(),
		client:       client,
		delegate:     delegate,
		state:        state,
		transport:    transport,
		usage:        newUsageQueue(cfg.Identity, state, transport),
		logger:       cfg.Identity.Logger(),
		backoff:      backoff.New(cfg.ReconnectMinBackoff, cfg.ReconnectMaxBackoff),
		syncNow:      make(chan syncInvocation, 1),
		heartbeatNow: make(chan struct{}, 1),
		usageNow:     make(chan struct{}, 1),
	}
}

func (p *Processor[C, S]) Run(ctx context.Context) error {
	if p.client == nil || p.delegate == nil || p.state == nil || p.transport == nil {
		return errors.New("agent processor dependencies are required")
	}
	if err := p.initializeSettings(ctx); err != nil {
		return err
	}
	if err := p.initializeLifecycle(ctx); err != nil {
		return err
	}
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error { p.connectionLoop(groupCtx); return nil })
	group.Go(func() error { p.syncLoop(groupCtx); return nil })
	group.Go(func() error {
		p.runTicker(groupCtx, p.cfg.CredentialSyncInterval, func(context.Context) {
			p.requestSync(groupCtx, SyncRequest{Trigger: SyncPeriodic})
		})
		return nil
	})
	group.Go(func() error { p.telemetryLoop(groupCtx); return nil })
	group.Go(func() error { p.deliveryLoop(groupCtx); return nil })
	group.Go(func() error { p.heartbeatLoop(groupCtx); return nil })
	return group.Wait()
}

func (p *Processor[C, S]) OpenStream(ctx context.Context, conn grpc.ClientConnInterface) (Stream[S], error) {
	return p.delegate.OpenStream(ctx, conn)
}

func (p *Processor[C, S]) Connected(ctx context.Context) {
	p.backoff.Reset()
	p.requestSync(ctx, SyncRequest{Trigger: SyncConnected})
	requestSignal(p.heartbeatNow)
	requestSignal(p.usageNow)
}

func (p *Processor[C, S]) ApplyAuthRefresh(ctx context.Context, refresh *commonproto.AuthRefresh) (int64, error) {
	return p.syncCredentials(ctx, SyncRequest{Trigger: SyncRefresh, Refresh: refresh})
}

func (p *Processor[C, S]) ApplyServerConfig(ctx context.Context, command C) *commonproto.ServerConfigApplyResult {
	if p.maintenance.Load() {
		return &commonproto.ServerConfigApplyResult{Status: "failed", Error: protocol.ServerInMaintenance}
	}
	return p.delegate.ApplyServerConfig(ctx, command)
}

func (p *Processor[C, S]) ExecuteRuntimeCommand(ctx context.Context, command *commonproto.RuntimeCommand) *commonproto.RuntimeCommandResult {
	if p.maintenance.Load() {
		return &commonproto.RuntimeCommandResult{Status: "error", Error: protocol.ServerInMaintenance}
	}
	return p.delegate.ExecuteRuntimeCommand(ctx, command)
}

func (p *Processor[C, S]) connectionLoop(ctx context.Context) {
	var loggedAt time.Time
	for ctx.Err() == nil {
		err := p.client.Run(ctx, p)
		if ctx.Err() != nil {
			return
		}
		if err == nil {
			err = errors.New("gRPC stream ended")
		}
		delay := p.backoff.Next()
		if time.Since(loggedAt) >= time.Minute {
			p.logger.Error("gRPC stream failed", "event", "grpc_stream", "retry_after", delay, "error", err)
			loggedAt = time.Now()
		}
		sleepContext(ctx, delay)
	}
}

func (p *Processor[C, S]) syncLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case invocation := <-p.syncNow:
			runCtx := invocation.ctx
			if runCtx == nil {
				runCtx = ctx
			}
			if _, err := p.syncCredentials(runCtx, invocation.request); err != nil && runCtx.Err() == nil && !errors.Is(err, ErrMaintenance) {
				p.logger.Error("credential sync failed", "event", "credential_sync", "trigger", invocation.request.Trigger, "error", err)
			}
		}
	}
}

func (p *Processor[C, S]) requestSync(ctx context.Context, request SyncRequest) {
	if !p.client.IsConnected() {
		return
	}
	select {
	case p.syncNow <- syncInvocation{ctx: ctx, request: request}:
	case <-ctx.Done():
	}
}

func (p *Processor[C, S]) syncCredentials(ctx context.Context, request SyncRequest) (int64, error) {
	p.syncMu.Lock()
	defer p.syncMu.Unlock()
	if p.maintenance.Load() {
		return 0, ErrMaintenance
	}
	if !p.client.IsConnected() {
		return 0, ErrDisconnected
	}
	cursor, err := p.delegate.SyncCredentials(ctx, request)
	requestSignal(p.usageNow)
	return cursor, err
}

func (p *Processor[C, S]) collectTelemetry(ctx context.Context) {
	if p.maintenance.Load() {
		return
	}
	if err := p.observeTelemetry(ctx); err != nil {
		p.logger.Error("traffic collection failed", "event", "traffic_collect", "error", err)
	}
	requestSignal(p.usageNow)
}

func (p *Processor[C, S]) observeTelemetry(ctx context.Context) error {
	p.trafficMu.Lock()
	defer p.trafficMu.Unlock()
	var snapshot TelemetrySnapshot
	if p.cfg.CounterIdentityFromTelemetry {
		snapshot = p.delegate.CollectTelemetry(ctx)
		if snapshot.TrafficError == nil && snapshot.Traffic.InvocationID == "" {
			return errors.New("native telemetry has no counter identity")
		}
	} else {
		before, err := p.cfg.ReadInvocation(ctx, p.cfg.ServiceName)
		if err != nil {
			return err
		}
		snapshot = p.delegate.CollectTelemetry(ctx)
		after, err := p.cfg.ReadInvocation(ctx, p.cfg.ServiceName)
		if err != nil {
			return err
		}
		if before != after {
			before = after
			snapshot = p.delegate.CollectTelemetry(ctx)
			after, err = p.cfg.ReadInvocation(ctx, p.cfg.ServiceName)
			if err != nil {
				return err
			}
			if before != after {
				return errors.New("VPN restarted during repeated telemetry collection")
			}
		}
		snapshot.Traffic.InvocationID = before
	}
	trafficErr := snapshot.TrafficError
	if trafficErr == nil {
		trafficErr = p.usage.Observe(ctx, snapshot.Traffic)
	}
	if snapshot.OnlineError != nil {
		p.logger.Error("online collection failed", "event", "online_collect", "error", snapshot.OnlineError)
	} else if snapshot.Online != nil && p.client.IsConnected() {
		snapshot.Online.NodeId = protocol.ToProtoUUID(p.cfg.Identity.NodeID)
		if err := p.client.SendOnline(ctx, snapshot.Online); err != nil {
			if !errors.Is(err, ErrDisconnected) {
				p.logger.Error("online report send failed", "event", "online_send", "error", err)
			}
		}
	}
	return trafficErr
}

func (p *Processor[C, S]) telemetryLoop(ctx context.Context) {
	runWithTimeout(ctx, telemetryCollectionTimeout, p.collectTelemetry)
	ticker := time.NewTicker(p.telemetryInterval())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.telemetryChanged:
			ticker.Reset(p.telemetryInterval())
		case <-ticker.C:
			runWithTimeout(ctx, telemetryCollectionTimeout, p.collectTelemetry)
		}
	}
}

func (p *Processor[C, S]) deliveryLoop(ctx context.Context) {
	p.runDeliveryLoop(ctx, 30*time.Second)
}

func (p *Processor[C, S]) flushUsage(ctx context.Context) error {
	if !p.client.IsConnected() {
		return nil
	}
	if err := p.transport.RequeueExpiredLeases(ctx, p.cfg.Identity.NodeID, p.usage.expirationPolicy()); err != nil {
		return err
	}
	if err := p.prepareOutbox(ctx); err != nil {
		return err
	}
	for count := 0; count < 100 && ctx.Err() == nil && p.client.IsConnected(); count++ {
		messages, err := p.transport.LeasePending(ctx, p.cfg.Identity.NodeID, 10, time.Minute, p.usage.expirationPolicy())
		if err != nil || len(messages) == 0 {
			return err
		}
		if err := p.deliverBatch(ctx, messages); err != nil {
			return err
		}
		count += len(messages) - 1
	}
	return ctx.Err()
}

func (p *Processor[C, S]) sendTelemetry(ctx context.Context, msg transportstore.Message) (*commonproto.UsageAck, error) {
	sendCtx, cancel := context.WithDeadline(ctx, msg.Deadline)
	var ack *commonproto.UsageAck
	var err error
	switch msg.Type {
	case "traffic_batch":
		var batch *commonproto.UsageBatch
		batch, err = decodeUsageBatch(msg)
		if err == nil {
			ack, err = p.client.SendUsageBatch(sendCtx, msg.ID, batch)
		}
	case "vpn_state":
		var interval *commonproto.VPNState
		interval, err = decodeVPNState(msg)
		if err == nil {
			ack, err = p.client.SendVPNState(sendCtx, msg.ID, interval)
		}
	default:
		err = errors.New("unknown telemetry message type")
	}
	cancel()
	if err != nil || !ack.GetOk() {
		if err == nil {
			err = errors.New("usage batch rejected")
		}
		return nil, err
	}
	return ack, nil
}

func (p *Processor[C, S]) heartbeatLoop(ctx context.Context) {
	p.sendHeartbeatWithTimeout(ctx)
	ticker := time.NewTicker(p.heartbeatInterval())
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-p.heartbeatChanged:
			ticker.Reset(p.heartbeatInterval())
			p.sendHeartbeatWithTimeout(ctx)
		case <-p.heartbeatNow:
			p.sendHeartbeatWithTimeout(ctx)
		case <-ticker.C:
			p.sendHeartbeatWithTimeout(ctx)
		}
	}
}

func (p *Processor[C, S]) sendHeartbeatWithTimeout(ctx context.Context) {
	runWithTimeout(ctx, heartbeatCheckTimeout, p.sendHeartbeat)
}

func (p *Processor[C, S]) sendHeartbeat(ctx context.Context) {
	if !time.Now().Before(p.transportCleanupAt) {
		p.transportCleanupAt = time.Now().Add(15 * time.Minute)
		if !p.client.IsConnected() {
			if err := p.transport.RequeueExpiredLeases(ctx, p.cfg.Identity.NodeID, p.usage.expirationPolicy()); err != nil {
				p.logger.Warn("expired telemetry recovery failed", "error", err)
			}
		}
		if err := p.state.CleanupTelemetry(ctx, time.Now().UnixMilli()); err != nil {
			p.logger.Warn("telemetry cleanup failed", "error", err)
		}
		if err := p.transport.Cleanup(ctx, p.usage.cleanupPolicy()); err != nil {
			p.logger.Warn("transport cleanup failed", "error", err)
			p.transportCleanupAt = time.Now().Add(time.Minute)
		}
	}
	p.enforceMaintenance(ctx)
	runtimeStatus, err := p.delegate.RuntimeStatus(ctx)
	if err != nil {
		p.logger.Error("runtime status collection failed", "event", "runtime_status", "error", err)
		runtimeStatus = "unknown"
	}
	observe := p.state.ObserveRuntime
	if st, ok := p.state.(interface {
		ObserveRuntimeInterval(context.Context, util.UUID, string, int64, time.Duration) error
	}); ok {
		interval := p.heartbeatInterval()
		observe = func(ctx context.Context, id util.UUID, status string, at int64) error {
			return st.ObserveRuntimeInterval(ctx, id, status, at, interval)
		}
	}
	if err := observe(ctx, p.runID, runtimeStatus, time.Now().UnixMilli()); err != nil {
		p.logger.Error("VPN history observation failed", "error", err)
	}
	if !p.client.IsConnected() {
		return
	}
	heartbeat := commonproto.Heartbeat{
		NodeId:                    protocol.ToProtoUUID(p.cfg.Identity.NodeID),
		AgentVersion:              p.cfg.AgentVersion,
		ProtocolVersion:           p.cfg.ProtocolVersion,
		RuntimeStatus:             runtimeStatus,
		HeartbeatIntervalSeconds:  uint32(p.heartbeatInterval() / time.Second),
		CollectionIntervalSeconds: uint32(p.telemetryInterval() / time.Second),
	}
	if p.cfg.CertificateObservation != nil {
		heartbeat.Certificate = p.cfg.CertificateObservation()
	}
	if err := p.client.SendHeartbeat(ctx, &heartbeat); err != nil {
		p.logger.Error("heartbeat send failed", "event", "heartbeat", "error", err)
	}
}

func (p *Processor[C, S]) runTicker(ctx context.Context, interval time.Duration, fn func(context.Context)) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			runWithTimeout(ctx, interval, fn)
		}
	}
}

func normalizeConfig(cfg ProcessorConfig) ProcessorConfig {
	if cfg.ReadInvocation == nil {
		cfg.ReadInvocation = command.InvocationID
	}
	if cfg.CredentialSyncInterval <= 0 {
		cfg.CredentialSyncInterval = 30 * time.Second
	}
	if cfg.TelemetryInterval <= 0 {
		cfg.TelemetryInterval = 30 * time.Second
	}
	if cfg.HeartbeatInterval <= 0 {
		cfg.HeartbeatInterval = 20 * time.Second
	}
	if cfg.ReconnectMinBackoff <= 0 {
		cfg.ReconnectMinBackoff = time.Second
	}
	if cfg.ReconnectMaxBackoff < cfg.ReconnectMinBackoff {
		cfg.ReconnectMaxBackoff = max(cfg.ReconnectMinBackoff, 5*time.Minute)
	}
	return cfg
}

func runWithTimeout(ctx context.Context, timeout time.Duration, fn func(context.Context)) {
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	fn(runCtx)
}

func requestSignal(ch chan<- struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func sleepContext(ctx context.Context, delay time.Duration) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
