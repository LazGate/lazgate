package masque

import (
	"context"

	"google.golang.org/grpc"
	pb "laz/generated/nodeproto/masque"
	agentcommon "laz/internal/agent/common"
	"laz/internal/agent/masque/auth"
	"laz/internal/agent/masque/config"
	"laz/internal/agent/masque/native"
	"laz/internal/common/protocol"
	masqueconfig "laz/internal/common/protocol/masque/config"
	"net/url"
)

const ProtocolVersion = "masque-agent-grpc-v1"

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
	statsURL, _ := url.Parse(cfg.Masque.StatsURL)
	client := native.New(native.Options{StatsURL: cfg.Masque.StatsURL, ServiceName: cfg.Masque.ServiceName, LogLines: cfg.Runtime.LogLines,
		ConfigPath: cfg.Masque.ConfigPath, BinaryPath: cfg.Masque.BinaryPath,
		Integration: masqueconfig.Integration{BindIPv6: cfg.Masque.BindIPv6, AuthorizationURL: "http://" + cfg.Masque.AuthListen + "/authorize", AccountingAddress: statsURL.Host, HealthAddress: cfg.Masque.HealthAddress, CertificatePath: cfg.Masque.CertificatePath, PrivateKeyPath: cfg.Masque.PrivateKeyPath, ClientCAPath: cfg.Masque.ClientCAPath},
	})
	defer client.Close()
	server := agentcommon.NewProtocolClient[*pb.EditServerConfig, *pb.AuthManifestResponse, *pb.ServerMessage](identity, cfg.Config, version, ProtocolVersion, transport)
	syncer := newCredentialSync(st, server, client)
	delegate := agentcommon.NewDelegate(agentcommon.DelegateConfig[*pb.EditServerConfig, *pb.ServerMessage]{
		Component: "masque", Logger: identity.Logger(),
		SetVPNRunning: client.SetRunning,
		OpenStream: func(ctx context.Context, conn grpc.ClientConnInterface) (agentcommon.Stream[*pb.ServerMessage], error) {
			return pb.NewAgentClient(conn).Connect(ctx)
		},
		Syncer: syncer, Reconciler: configuration{cfg.NodeID, client},
		Executor:           &agentcommon.CommandExecutor{UnsupportedMessage: "unsupported MASQUE command", Handlers: map[string]agentcommon.RuntimeHandler{protocol.RestartVPN: client.Restart, protocol.CollectLogs: client.Logs}},
		TelemetryCollector: agentcommon.NewTelemetryCollector(telemetrySource{client}, agentcommon.UUIDAuthLookup{}), RuntimeCollector: runtimeCollector{client},
	})
	pc := agentcommon.NewProcessorConfig(cfg.Config, cfg.Masque.ServiceName, version, ProtocolVersion)
	pc.CounterIdentityFromTelemetry = true
	processor := agentcommon.NewProcessor[*pb.EditServerConfig, *pb.ServerMessage](pc, server, delegate, st, transport)
	return agentcommon.RunLocalHTTP(ctx, cfg.Masque.AuthListen, auth.Handler(st), processor.Run)
}
