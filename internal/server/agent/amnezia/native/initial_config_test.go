package native

import (
	config "laz/internal/server/agent/amnezia/config"
	"laz/internal/server/common/model"
	"strings"
	"testing"
)

func TestFirstConfigurationUsesSelectedParametersAndStableKeys(t *testing.T) {
	private, public, err := config.GenerateKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	header, err := config.GeneratePresharedKey()
	if err != nil {
		t.Fatal(err)
	}
	c := model.AmneziaWGNodeConfig{ServerPrivateKey: private, ServerPublicKey: public, HeaderProtectionKey: header, EndpointHost: "vpn.example.com", EndpointPort: 51820, ListenPort: 51820, ServerIPv4: "10.8.1.254", ClientIPv4CIDR: "10.8.1.0/24", FirstClientIPv4: "10.8.1.1", LastClientIPv4: "10.8.1.253", DNS: "1.1.1.1", MTU: 1280, JC: 5, JMin: 40, JMax: 70, S1: 32, S2: 48, S3: 16, S4: 16, H1: "100-200", H2: "2", H3: "3", H4: "4", I1: "<r 8>", ContentPaddingAddition: "32-128", RandomTrailers: true, TimingsJSON: `{"RekeyTimeout":"2-5"}`}
	raw, err := InitialConfiguration(c)
	if err != nil {
		t.Fatal(err)
	}
	document, err := DecodeConfiguration(raw)
	if err != nil {
		t.Fatal(err)
	}
	if err = document.VerifyInitial(c); err != nil {
		t.Fatal(err)
	}
	script := awgLaunchScript(InterfaceOptions{Subnet: c.ClientIPv4CIDR, ListenPort: c.ListenPort, Configuration: &c})
	for _, want := range []string{"Address = 10.8.1.254/24", "I1 = <r 8>", "RekeyTimeout = 2-5", "H1 = 100-200", private, header} {
		if !strings.Contains(script, want) {
			t.Fatalf("initial configuration omitted %q", strings.Split(want, " = ")[0])
		}
	}
	if strings.Contains(script, "awg genkey") || strings.Contains(raw, "[Peer]") {
		t.Fatal("generated a second identity or sample peer")
	}
	c.I1 = "<r 9>"
	if document.VerifyInitial(c) == nil {
		t.Fatal("accepted different initial settings")
	}
}
