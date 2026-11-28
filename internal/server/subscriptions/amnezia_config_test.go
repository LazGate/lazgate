package subscriptions

import (
	awgconfig "laz/internal/common/protocol/amnezia/config"
	"laz/internal/common/util"
	"strings"
	"testing"

	nativeawg "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/common/model"
)

func TestDualStackClientConfig(t *testing.T) {
	c := completeNodeConfig()
	c.NodeID = util.New()
	c.OutgoingIPv6 = true
	c.ClientRouteAllowedIPs = "0.0.0.0/0, ::/0"
	c.EndpointHost = "2001:db8::1"
	conf, err := RenderClientConf(c, model.AmneziaWGConnectionMaterial{ClientPrivateKey: "private", PresharedKey: "psk", AssignedIPv4: "10.8.1.2"})
	if err != nil {
		t.Fatal(err)
	}
	ip, _ := awgconfig.TunnelIPv6(c.NodeID, "10.8.1.2")
	for _, want := range []string{"Address = 10.8.1.2/32, " + ip.String() + "/128", "AllowedIPs = 0.0.0.0/0, ::/0", "Endpoint = [2001:db8::1]:51820"} {
		if !strings.Contains(conf, want) {
			t.Fatal(want, conf)
		}
	}
}

func TestRenderClientConfContainsCompleteAmneziaWGParameters(t *testing.T) {
	config := completeNodeConfig()
	conf, err := RenderClientConf(config, model.AmneziaWGConnectionMaterial{
		ClientPrivateKey: "client-private",
		PresharedKey:     "preshared",
		AssignedIPv4:     "10.8.1.2",
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, expected := range []string{"Jc = 4", "Jmin = 40", "S4 = 22", "H4 = 400", "I5 = <r 55>", "RandomTrailers = off", "DisableCookies = off"} {
		if !strings.Contains(conf, expected) {
			t.Fatalf("client config does not contain %q:\n%s", expected, conf)
		}
	}
}

func TestValidateNodeConfigRejectsMissingAmneziaWGParameter(t *testing.T) {
	config := completeNodeConfig()
	config.I5 = "<r 0>"
	if err := nativeawg.ValidateNodeConfig(config); err == nil || !strings.Contains(err.Error(), "I5") {
		t.Fatalf("expected i5 validation error, got %v", err)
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

func TestNativeAWGTrimsValidatedMaterial(t *testing.T) {
	c := completeNodeConfig()
	c.ServerPublicKey = "  server-public  "
	out, err := RenderClientConf(c, model.AmneziaWGConnectionMaterial{ClientPrivateKey: "  private  ", PresharedKey: "  psk  ", AssignedIPv4: "10.8.1.2"})
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"PrivateKey = private\n", "PublicKey = server-public\n", "PresharedKey = psk\n"} {
		if !strings.Contains(out, line) {
			t.Fatal("validated whitespace not normalized")
		}
	}
}
