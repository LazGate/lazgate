package amneziasettings

import (
	"strings"
	"testing"

	"laz/internal/common/protocol"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

func TestIPv6AddressSentToAgent(t *testing.T) {
	c := completeNodeConfig()
	c.NodeID = util.New()
	c.ConfigVersionMS = 1
	c.OutgoingIPv6 = true
	command, err := EditServerConfig(c)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(command.ServerConfig.Ipv6Address, "/64") || !strings.HasPrefix(command.ServerConfig.Ipv6Address, "fd") {
		t.Fatal(command.ServerConfig.Ipv6Address)
	}
}

func TestEditServerConfigContainsCompleteAmneziaWGParameters(t *testing.T) {
	config := completeNodeConfig()
	config.NodeID = util.New()
	config.ConfigVersionMS = 123
	command, err := EditServerConfig(config)
	if err != nil {
		t.Fatal(err)
	}
	serverConfig := command.GetServerConfig()
	if protocol.UUIDValue(command.GetNodeId()) != config.NodeID || command.GetRevision() != 123 || serverConfig.GetJc() != 4 || serverConfig.GetI5() != "<r 55>" || serverConfig.GetServerPrivateKey() != "server-private" || serverConfig.GetServerIpv4() != "10.8.1.1" || serverConfig.GetClientIpv4Cidr() != "10.8.1.0/24" || serverConfig.GetListenPort() != 51820 {
		t.Fatalf("unexpected edit command: %+v", command)
	}
}

func completeNodeConfig() model.AmneziaWGNodeConfig {
	return model.AmneziaWGNodeConfig{
		EndpointHost: "awg.example", EndpointPort: 51820, ListenPort: 51820,
		ServerIPv4: "10.8.1.1", ClientIPv4CIDR: "10.8.1.0/24", FirstClientIPv4: "10.8.1.2", LastClientIPv4: "10.8.1.254",
		DNS: "1.1.1.1", MTU: 1376, PersistentKeepalive: 25, ClientRouteAllowedIPs: "0.0.0.0/0",
		ServerPrivateKey: "server-private", ServerPublicKey: "server-public",
		JC: 4, JMin: 40, JMax: 70, S1: 16, S2: 97, S3: 33, S4: 22,
		H1: "100", H2: "200", H3: "300", H4: "400", I1: "<r 11>", I2: "<r 22>", I3: "<r 33>", I4: "<r 44>", I5: "<r 55>",
	}
}
