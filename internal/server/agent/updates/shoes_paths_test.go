package updates

import (
	"context"
	"strings"
	"testing"

	"laz/internal/common/firewall"
	sh "laz/internal/common/protocol/shoes/config"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type shoesPathStore struct{ Store }

func (shoesPathStore) GetActiveNodeInstance(util.UUID) (model.NodeInstance, error) {
	return model.NodeInstance{Host: "192.0.2.1"}, nil
}

func TestVerifyUpdatedShoesPaths(t *testing.T) {
	cfg := sh.Defaults()
	cfg.Port = 24443
	cfg.Salamander = "secret-probe"
	data, err := cfg.Render("example.org", sh.Integration{AuthSocket: "/run/auth", ManagementSocket: "/run/control"})
	if err != nil {
		t.Fatal(err)
	}
	read := false
	s := Service{Store: shoesPathStore{}, RunRemote: func(_ context.Context, _ util.UUID, script string) (string, error) {
		if script == firewall.InspectPublicIPv6 {
			return "GLOBAL6: no", nil
		}
		if !strings.Contains(script, "'shoes' 'config.yaml' 'root'") {
			t.Fatalf("unexpected command: %s", script)
		}
		read = true
		return string(data), nil
	}}
	p := Plan{Inventory: Inventory{UFWMode: firewall.UFWActive}, Components: []PlannedComponent{{Installed: Installed{Component: Shoes}}}}
	for _, f := range []firewall.Flow{{Family: firewall.IPv4, Direction: firewall.Incoming, Transport: firewall.UDP, Port: 24443}, {Family: firewall.IPv4, Direction: firewall.Incoming, Transport: firewall.TCP, Port: 80}} {
		p.NetworkPaths = append(p.NetworkPaths, firewall.PlanEntry{Requirement: firewall.Requirement{Component: "shoes", Flow: f}})
	}
	if e := s.VerifyUpdatedPaths(t.Context(), util.New(), p); e != nil || !read {
		t.Fatal("Shoes path verification", e)
	}
	data = []byte("invalid")
	if s.VerifyUpdatedPaths(t.Context(), util.New(), p) == nil {
		t.Fatal("malformed configuration accepted")
	}
}

func TestReleaseManifestSelection(t *testing.T) {
	for v, want := range map[string]string{"v0.1.19": "release.json", "0.1.18": "release.json", "v0.1.20-rc.1": "release-v2.json", "0.1.20": "release-v2.json"} {
		if manifestName(v) != want {
			t.Fatal(v)
		}
	}
}
