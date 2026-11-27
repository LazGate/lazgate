package hysteria

import (
	"testing"
)

func TestHysteriaStateKeepsCanonicalIPAndCountry(t *testing.T) {
	command := Hysteria2Command{Request: Hysteria2Request{
		SSHHost: "::ffff:104.128.142.63", BootstrapPassword: "secret", NodeName: "Node", Region: "fi",
	}, ServerURL: "https://panel.example", AgentGRPCTarget: "panel.example:9443", AgentDownloadBase: "https://downloads.example"}
	state, err := InitialInstallState(command)
	if err != nil {
		t.Fatal(err)
	}
	if state.Input.SSHHost != "104.128.142.63" || state.Input.Region != "FI" ||
		state.PublicDomain != "h2.104-128-142-63.sslip.io" {
		t.Fatal("installation state lost canonical IP/country or generated wrong domain")
	}
	command.Request.SSHHost = "server.example"
	if _, err := InitialInstallState(command); err == nil {
		t.Fatal("hostname accepted in IP field")
	}
}
