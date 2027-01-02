package web

import (
	"strings"
	"testing"

	"laz/internal/common/protocol/shoes/config"
	"laz/internal/server/agent/shoes"
)

func TestShoesInstallationDomainAndWebPorts(t *testing.T) {
	a := new(App)
	in := shoes.InstallRequest{SSHHost: "192.0.2.3", BootstrapPassword: "fixture", NodeName: "Shoes", Region: "FI", Settings: config.Defaults()}
	in.Settings.Web = &config.Web{Mode: "auto", Content: "hello", Status: 200}
	plan := a.planShoesInstallation(in)
	if plan.Domain != "sh2.192-0-2-3.sslip.io" || !plan.StandaloneHTTPS || len(plan.Ports) != 1 || plan.Ports[0].Protocol != "udp" {
		t.Fatal("automatic website or domain not checked")
	}
	in.PublicDomain = "node.example.org"
	in.Settings.Web = &config.Web{Mode: "manual", Content: "hello", Status: 200, HTTPS: "[::]:8443"}
	plan = a.planShoesInstallation(in)
	if plan.Domain != in.PublicDomain || plan.StandaloneHTTPS || len(plan.Ports) != 2 || plan.Ports[1].Protocol != "tcp" || plan.Ports[1].Number != 8443 || plan.Ports[1].Field != "settings.masquerade.listen_https" {
		t.Fatal("manual HTTPS not checked")
	}
	if err := plan.ValidatePort(1, 8444); err != nil || in.Settings.Web.HTTPS != "[::]:8443" {
		t.Fatal("suggestion changed input or was rejected", err)
	}
}

func TestShoesArtifactSources(t *testing.T) {
	a := &App{shoesInstall: shoes.NewInstaller(nil), agentDownloadBase: "https://artifacts.example.org/panel/"}
	plan := a.planShoesInstallation(shoes.InstallRequest{Settings: config.Defaults()})
	for _, c := range plan.Commands {
		if c.ID != "artifacts" {
			continue
		}
		for _, part := range []string{shoes.ReleaseURL + "/shoes-linux-", shoes.ReleaseURL + "/checksums.txt", "https://artifacts.example.org/panel/lazgate-shoes-agent-linux-", "https://artifacts.example.org/panel/checksums.txt", "https://artifacts.example.org/panel/release-v2.json"} {
			if !strings.Contains(c.Script, part) {
				t.Fatalf("preflight missing %q", part)
			}
		}
		return
	}
	t.Fatal("no artifact preflight")
}
