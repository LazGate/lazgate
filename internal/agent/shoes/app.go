package shoes

import (
	"context"

	"google.golang.org/grpc"
	pb "laz/generated/nodeproto/shoes"
	agentcommon "laz/internal/agent/common"
	"laz/internal/agent/common/command"
	"laz/internal/agent/hysteria/auth"
	"laz/internal/agent/shoes/config"
	"laz/internal/agent/shoes/native"
	"laz/internal/common/protocol"
)

const ProtocolVersion = "shoes-agent-grpc-v1"

func Run(ctx context.Context, cfg config.Config, version string) error {
	if err := config.Validate(cfg); err != nil {
		return err
	}
	st, transport, closeStores, err := agentcommon.OpenStores(cfg.StatePath, cfg.TransportPath)
	if err != nil {
		return err
	}
	defer closeStores()
	identity := cfg.Identity()
	client := native.New(cfg.Shoes.ManagementSocket)
	defer client.Close()
	svc := &service{cfg: cfg, client: client, rt: command.New(command.WithOutputLimit(4 << 20))}
	server := agentcommon.NewProtocolClient[*pb.EditServerConfig, *pb.AuthManifestResponse, *pb.ServerMessage](identity, cfg.Config, version, ProtocolVersion, transport)
	source := &telemetrySource{client: client}
	delegate := agentcommon.NewDelegate(agentcommon.DelegateConfig[*pb.EditServerConfig, *pb.ServerMessage]{
		Component: config.AgentType, Logger: identity.Logger(), SetVPNRunning: svc.SetRunning,
		OpenStream: func(ctx context.Context, conn grpc.ClientConnInterface) (agentcommon.Stream[*pb.ServerMessage], error) {
			return pb.NewAgentClient(conn).Connect(ctx)
		},
		Syncer: newCredentialSync(st, server, client.Kick), Reconciler: svc,
		Executor:           &agentcommon.CommandExecutor{UnsupportedMessage: "unsupported Shoes command", Handlers: map[string]agentcommon.RuntimeHandler{protocol.ShoesHealth: svc.health, protocol.RestartVPN: svc.Restart, protocol.CollectLogs: svc.Logs}},
		TelemetryCollector: agentcommon.NewTelemetryCollector(source, agentcommon.UUIDAuthLookup{}), RuntimeCollector: svc,
	})
	pc := agentcommon.NewProcessorConfig(cfg.Config, config.ServiceName, version, ProtocolVersion)
	pc.CounterIdentityFromTelemetry = true
	pc.CertificateObservation = source.certificate.Load
	processor := agentcommon.NewProcessor[*pb.EditServerConfig, *pb.ServerMessage](pc, server, delegate, st, transport)
	return agentcommon.RunLocalUnixHTTP(ctx, cfg.Shoes.AuthSocket, auth.New(st).Handler(), processor.Run)
}
