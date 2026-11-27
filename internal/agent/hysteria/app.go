package hysteria

import (
	"context"

	hysteriaproto "laz/generated/nodeproto/hysteria"
	agentcommon "laz/internal/agent/common"
	"laz/internal/agent/hysteria/auth"
	agentconfig "laz/internal/agent/hysteria/config"

	statsapi "laz/internal/agent/hysteria/native"

	"google.golang.org/grpc"
)

const protocolVersion = "agent-grpc-v1"

func Run(ctx context.Context, cfg agentconfig.Config, version string) error {
	st, transport, closeStores, err := agentcommon.OpenStores(cfg.StatePath, cfg.TransportPath)
	if err != nil {
		return err
	}
	defer closeStores()

	identity := cfg.Identity()
	logger := identity.Logger()
	stats := statsapi.New(statsapi.Options{
		BaseURL:     cfg.Hysteria2.StatsURL,
		Secret:      cfg.Hysteria2.StatsSecret,
		ConfigPath:  cfg.Hysteria2.ConfigPath,
		ServiceName: cfg.Hysteria2.ServiceName,
		LogLines:    cfg.Runtime.LogLines,
	})
	serverClient := agentcommon.NewProtocolClient[*hysteriaproto.EditServerConfig, *hysteriaproto.AuthManifestResponse, *hysteriaproto.ServerMessage](identity, cfg.Config, version, protocolVersion, transport)
	vpn := &localVPN{Client: stats}
	syncer := newCredentialSync(st, serverClient, stats)
	delegate := agentcommon.NewDelegate(agentcommon.DelegateConfig[*hysteriaproto.EditServerConfig, *hysteriaproto.ServerMessage]{
		Component:     "hysteria2",
		SetVPNRunning: vpn.SetRunning,
		OpenStream: func(ctx context.Context, conn grpc.ClientConnInterface) (agentcommon.Stream[*hysteriaproto.ServerMessage], error) {
			return hysteriaproto.NewAgentClient(conn).Connect(ctx)
		},
		Syncer:             syncer,
		Reconciler:         newConfiguration(cfg.NodeID, vpn),
		Executor:           newRuntimeExecutor(vpn),
		TelemetryCollector: agentcommon.NewTelemetryCollector(telemetrySource{stats: stats}, st),
		RuntimeCollector:   NewRuntimeCollector(stats.Status),
		Logger:             logger,
	})
	processor := agentcommon.NewProcessor[*hysteriaproto.EditServerConfig, *hysteriaproto.ServerMessage](
		func() agentcommon.ProcessorConfig {
			c := agentcommon.NewProcessorConfig(cfg.Config, cfg.Hysteria2.ServiceName, version, protocolVersion)
			c.ReadInvocation = stats.InvocationID
			return c
		}(), serverClient, delegate, st, transport,
	)

	return agentcommon.RunLocalHTTP(ctx, cfg.Hysteria2.AuthListen, auth.New(st).Handler(), processor.Run)
}
