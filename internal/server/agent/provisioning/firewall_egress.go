package provisioning

import (
	"context"
	"errors"
	"fmt"
	"laz/internal/common/agentlayout"
	"net"
	"strings"
	"time"

	"laz/internal/common/hostfirewall"
	"laz/internal/common/util"

	"golang.org/x/sync/errgroup"
	"gopkg.in/yaml.v3"
)

// A live diagnostic can traverse an already established gRPC stream. Also
// check that a new connection can authenticate using the service's credentials.
const agentTransportProbe = `import socket, ssl, sys
http_host, http_port, host, port, ca, cert, key = sys.argv[1:]
with socket.create_connection((http_host, int(http_port)), timeout=4):
    pass
trust = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
trust.minimum_version = ssl.TLSVersion.TLSv1_2
trust.load_verify_locations(cafile=ca)
trust.load_cert_chain(cert, key)
trust.set_alpn_protocols(["h2"])
with socket.create_connection((host, int(port)), timeout=4) as connection:
    with trust.wrap_socket(connection, server_hostname=host) as stream:
        if stream.selected_alpn_protocol() != "h2":
            sys.exit("agent gRPC endpoint did not negotiate HTTP/2")
        stream.sendall(b"PRI * HTTP/2.0\r\n\r\nSM\r\n\r\n" + bytes.fromhex("000000040000000000"))
        # Reading the server preface also catches a TLS 1.3 client-cert alert.
        header = stream.makefile("rb").read(9)
        if len(header) != 9 or header[3:] != bytes.fromhex("040000000000"):
            sys.exit("missing HTTP/2 server settings")
`

// AgentExchange issues a fresh read-only request to a specific installed agent.
type AgentExchange func(context.Context, string, util.UUID, util.UUID) error

func VerifyAgentEgress(ctx context.Context, run RunCommand, exchange AgentExchange) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	group, ctx := errgroup.WithContext(ctx)
	for _, profile := range []string{"hysteria", "amnezia", "masque"} {
		group.Go(func() error { return verifyInstalledAgent(ctx, run, exchange, profile) })
	}
	return group.Wait()
}

func verifyInstalledAgent(ctx context.Context, run RunCommand, exchange AgentExchange, profile string) error {
	dir := "lazgate-" + profile + "-agent"
	raw, err := hostfirewall.ReadInstalledNetworkConfig(ctx, run, dir, "config.yaml", dir)
	if err != nil {
		return err
	}
	if raw == "" {
		return nil
	}
	var identity agentManagementConfig
	if yaml.Unmarshal([]byte(raw), &identity) != nil || identity.Node.IsZero() || identity.Installation.IsZero() {
		return fmt.Errorf("cannot identify installed %s agent", profile)
	}
	finish, err := beginSSHAction(withActionName(ctx, "Verify installed agent management connection"), "Panel", &sshActionDetails{Kind: "check", Host: profile})
	if err != nil {
		return err
	}
	checkErr := verifyAgentConnection(ctx, run, exchange, profile, identity)
	if err := errors.Join(checkErr, finish(checkErr)); err != nil {
		return err
	}
	return nil
}

type agentManagementConfig struct {
	Node util.UUID `yaml:"node_id"`
	HTTP string    `yaml:"server_url"`
	GRPC string    `yaml:"agent_grpc_target"`
	MTLS struct {
		CA   string `yaml:"ca_file"`
		Cert string `yaml:"cert_file"`
		Key  string `yaml:"key_file"`
	} `yaml:"mtls"`
	Installation util.UUID `yaml:"installation_id"`
}

func verifyAgentConnection(ctx context.Context, run RunCommand, exchange AgentExchange, profile string, identity agentManagementConfig) error {
	if exchange == nil {
		return fmt.Errorf("%s agent gRPC exchange unavailable", profile)
	}
	if err := exchange(ctx, profile, identity.Node, identity.Installation); err != nil {
		return fmt.Errorf("%s agent gRPC exchange: %w", profile, err)
	}
	httpEndpoint, err := hostfirewall.PanelHTTPEndpoint(identity.HTTP)
	if err != nil {
		return err
	}
	httpHost, httpPort, err := net.SplitHostPort(httpEndpoint.Address)
	if err != nil {
		return err
	}
	if identity.GRPC == "" {
		identity.GRPC = agentlayout.GRPCTargetFromURL(identity.HTTP)
	}
	host, port, err := net.SplitHostPort(identity.GRPC)
	if err != nil {
		return fmt.Errorf("invalid %s agent gRPC target", profile)
	}
	args := []string{"python3", "-I", "-c", agentTransportProbe, httpHost, httpPort, host, port, identity.MTLS.CA, identity.MTLS.Cert, identity.MTLS.Key}
	for i, arg := range args {
		args[i] = util.ShellQuote(arg)
	}
	unit := util.ShellQuote("lazgate-" + profile + "-agent.service")
	script := "set -eu\naccount=$(systemctl show -p User --value " + unit + ")\nrunuser -u \"${account:-root}\" -- " + strings.Join(args, " ")
	if _, err := run(ObservationContext(ctx), script); err != nil {
		return fmt.Errorf("%s agent management connection (HTTP TCP / gRPC mTLS): %w", profile, err)
	}
	return nil
}
