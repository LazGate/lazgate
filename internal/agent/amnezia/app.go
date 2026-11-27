package amnezia

import (
	"context"
	"time"

	amneziaproto "laz/generated/nodeproto/amnezia"
	agentcommon "laz/internal/agent/common"

	agentconfig "laz/internal/agent/amnezia/config"

	awgtools "laz/internal/agent/amnezia/native"

	"google.golang.org/grpc"
)

const protocolVersion = "amnezia-agent-grpc-v1"

func Run(ctx context.Context, cfg agentconfig.Config, version string) error {
	st, transport, closeStores, err := agentcommon.OpenStores(cfg.StatePath, cfg.TransportPath)
	if err != nil {
		return err
	}
	defer closeStores()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	identity := cfg.Identity()
	logger := identity.Logger()
	serverClient := agentcommon.NewProtocolClient[*amneziaproto.EditServerConfig, *amneziaproto.AuthManifestResponse, *amneziaproto.ServerMessage](identity, cfg.Config, version, protocolVersion, transport)
	tools := &localVPN{Client: awgtools.New(awgtools.Options{
		InterfaceName:  cfg.AmneziaWG.InterfaceName,
		ConfigPath:     cfg.AmneziaWG.ConfigPath,
		BootConfigPath: "/etc/amnezia/amneziawg/" + cfg.AmneziaWG.InterfaceName + ".conf",
		ServiceName:    cfg.AmneziaWG.ServiceName,
		AWGBinaryPath:  cfg.AmneziaWG.AWGBinaryPath,
		UseSudo:        cfg.AmneziaWG.UseSudo,
		LogLines:       cfg.Runtime.LogLines,
	})}
	maintenance, err := agentcommon.StoredMaintenance(ctx, st)
	if err != nil {
		return err
	}
	if !maintenance {
		if err := tools.Restore(ctx); err != nil {
			logger.Warn("initial VPN restoration failed; waiting for server instructions", "error", err)
		}
	}

	reconciler := newConfiguration(tools)
	syncer := newCredentialSync(st, reconciler, serverClient, tools)
	delegate := agentcommon.NewDelegate(agentcommon.DelegateConfig[*amneziaproto.EditServerConfig, *amneziaproto.ServerMessage]{
		Component:     "amneziawg",
		SetVPNRunning: tools.SetRunning,
		OpenStream: func(ctx context.Context, conn grpc.ClientConnInterface) (agentcommon.Stream[*amneziaproto.ServerMessage], error) {
			return amneziaproto.NewAgentClient(conn).Connect(ctx)
		},
		Syncer:             syncer,
		Reconciler:         reconciler,
		Executor:           newRuntimeExecutor(tools),
		TelemetryCollector: agentcommon.NewTelemetryCollector(telemetrySource{tools: tools, freshness: 3 * time.Minute}, st),
		RuntimeCollector:   NewRuntimeCollector(tools),
		Logger:             logger,
	})
	processor := agentcommon.NewProcessor[*amneziaproto.EditServerConfig, *amneziaproto.ServerMessage](
		func() agentcommon.ProcessorConfig {
			c := agentcommon.NewProcessorConfig(cfg.Config, cfg.AmneziaWG.ServiceName, version, protocolVersion)
			c.ReadInvocation = tools.InvocationID
			return c
		}(), serverClient, delegate, st, transport,
	)
	done := make(chan struct{})
	go func() {
		defer close(done)
		ticker := time.NewTicker(time.Hour)
		defer ticker.Stop()
		for {
			if err := tools.RefreshFirewall(ctx); err != nil && ctx.Err() == nil {
				logger.Error("GeoIP refresh failed; previous country lists retained", "error", err)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	err = processor.Run(ctx)
	cancel()
	<-done
	return err
}
