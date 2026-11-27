package config

import (
	agentcommon "laz/internal/agent/common"
	"laz/internal/common/util"
	"testing"
)

func TestConfigLoopbackBoundary(t *testing.T) {
	c := WithDefaults(Config{Config: agentcommon.Config{NodeID: util.New(), InstallationID: util.New(), ServerURL: "https://control.example.com", MTLS: agentcommon.MTLS{CAFile: "ca.pem", CertFile: "cert.pem", KeyFile: "key.pem"}}})
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	if c.AgentType != "masque" || c.StatePath != "/var/lib/lazgate-masque-agent/state.db" {
		t.Fatal(c)
	}
	if c.Masque.ServiceName != "laz-masque" {
		t.Fatal(c.Masque.ServiceName)
	}
	custom := c
	custom.Masque.ServiceName = "custom-masque.service"
	if WithDefaults(custom).Masque.ServiceName != custom.Masque.ServiceName {
		t.Fatal("explicit service name replaced")
	}
	for _, address := range []string{"0.0.0.0:80", "localhost:80", "127.0.0.1:0", "[::]:8080", "[::1]:65536"} {
		bad := c
		bad.Masque.AuthListen = address
		if Validate(bad) == nil {
			t.Fatal(address)
		}
	}
	for _, url := range []string{"http://example.com:9091", "http://127.0.0.1", "https://127.0.0.1:9091", "http://user:pass@127.0.0.1:9091", "http://127.0.0.1:9091/stats", "http://127.0.0.1:9091?clear=1"} {
		bad := c
		bad.Masque.StatsURL = url
		if Validate(bad) == nil {
			t.Fatal(url)
		}
	}
	c.Masque.AuthListen = "[::1]:28263"
	c.Masque.StatsURL = "http://[::1]:9091"
	if err := Validate(c); err != nil {
		t.Fatal(err)
	}
	c.AgentType = "hysteria2"
	if Validate(c) == nil {
		t.Fatal("cross-protocol agent accepted")
	}
}
