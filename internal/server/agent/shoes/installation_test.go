package shoes

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"
	"time"

	commonpb "laz/generated/nodeproto/agentcommon"
	"laz/internal/common/managedweb"
	"laz/internal/common/protocol/shoes/config"
	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/common"
	domain "laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
	"laz/internal/server/common/model"
)

type installed struct {
	InstallStore
	state    model.NodeRuntime
	exit     model.Hysteria2NodeConfig
	material model.Hysteria2ConnectionMaterial
}

func (s installed) GetNodeRuntime(util.UUID) (model.NodeRuntime, error) { return s.state, nil }
func (s installed) GetNode(id util.UUID) (model.Node, error) {
	return model.Node{ID: id, Status: model.StatusActive, Type: model.NodeTypeNativeShoes}, nil
}
func (s installed) GetHysteria2NodeConfig(id util.UUID) (model.Hysteria2NodeConfig, error) {
	return s.exit, nil
}
func (s installed) CascadeState(context.Context) (domain.State, error) { return domain.State{}, nil }
func (s installed) GetHysteria2ConnectionMaterial(util.UUID) (model.Hysteria2ConnectionMaterial, error) {
	return s.material, nil
}

func TestWaitThroughQueue(t *testing.T) {
	i := NewInstaller(installed{})
	state := installState{NodeID: util.New(), InstallationID: util.New(), Deadline: time.Now().Add(90 * time.Second).UnixMilli()}
	step := "shoes.install.wait_agent"
	before := time.Now()
	r, e := i.Handle(t.Context(), state.message(step))
	if e != nil || len(r.Next) != 1 || r.Next[0].Type != step || r.Next[0].AvailableAt.Before(before.Add(2*time.Second)) {
		t.Fatal(e, r)
	}
	state.Deadline = before.UnixMilli()
	r, e = i.Handle(t.Context(), state.message(step))
	if e != nil || r.Status != queue.StatusFailed || len(r.Next) > 0 {
		t.Fatal(e, r)
	}
	i.store = installed{state: model.NodeRuntime{AgentStatus: "online", LastHeartbeatAt: time.Now()}}
	state.Deadline = time.Now().Add(time.Minute).UnixMilli()
	before = time.Now()
	r, e = i.Handle(t.Context(), state.message(step))
	var next installState
	if e != nil || len(r.Next) != 1 || r.Next[0].Type != "shoes.install.certificate" || json.Unmarshal(r.Next[0].Payload, &next) != nil || next.Deadline < before.Add(15*time.Minute).UnixMilli() {
		t.Fatal(e, r)
	}
}

func TestInstallerResources(t *testing.T) {
	for _, bad := range []string{"", "http://host/releases", "https://u:p@host/releases", "https://example.org/a?token=x", "https://host/#x"} {
		if ValidateSource(bad) == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
	download, e := binaryScript("https://example.org/1.0")
	if e != nil || !strings.Contains(download, "sha256sum -c") {
		t.Fatal(e)
	}
	route, e := managedweb.ShoesRouteScript("test.example.org", "127.0.0.1:19001", true)
	if e != nil || !strings.Contains(route, "reverse_proxy 127.0.0.1:19001") || !strings.Contains(route, "# LazGate route owner: shoes") {
		t.Fatal(e)
	}
	for _, script := range []string{download, route, config.GeoScript, serviceScript([]byte("[]\n")), ExistingInstallationCheck + portGuard(config.Defaults(), false)} {
		cmd := exec.Command("sh", "-n")
		cmd.Stdin = strings.NewReader(script)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%v %s", err, out)
		}
	}
	if !strings.Contains(ServiceUnit, "--no-reload") || strings.Contains(ServiceUnit, "--threads") || !strings.Contains(AgentUnit, "Group=shoes\n") {
		t.Fatal("unsafe unit")
	}
}

func TestManifestRevocation(t *testing.T) {
	c := common.StoredConnection[string]{ConnectionID: util.New(), Active: true}
	if _, err := credentialChange(t.Context(), c); err == nil {
		t.Fatal("missing verifier")
	}
	c.Material = "test-hash"
	up, err := credentialChange(t.Context(), c)
	if err != nil || up.GetPayload().GetPasswordHash() != c.Material {
		t.Fatal(err)
	}
	c.Active = false
	del, err := credentialChange(t.Context(), c)
	if err != nil || del.Payload != nil || del.Op != commonpb.CredentialChangeOp_CREDENTIAL_CHANGE_OP_DELETE {
		t.Fatal(err)
	}
}

func TestTransitCredential(t *testing.T) {
	node, exit, id := util.New(), util.New(), util.New()
	raw, _ := json.Marshal(config.Defaults())
	st := installed{exit: model.Hysteria2NodeConfig{NodeID: exit, EndpointHost: "exit.example.org", EndpointPort: 443, SettingsJSON: string(raw)}, material: model.Hysteria2ConnectionMaterial{ConnectionID: id, Password: "transit"}}
	service := SettingsOperation{Store: st}
	job := operations.CascadeUpdate{NodeID: node}
	job.Plan.Membership.NodeID = node
	job.Plan.Link.ExitNodeID = exit
	job.Plan.Link.ConnectionID = id
	b, err := service.tunnel(t.Context(), node, &job)
	var c config.Tunnel
	if err != nil || json.Unmarshal(b, &c) != nil || c.ID != id || c.Password != "transit" || c.Salamander != "" || !c.UDP {
		t.Fatal(err)
	}
	job.Plan.Link.ConnectionID = util.New()
	if _, err = service.tunnel(t.Context(), node, &job); err == nil {
		t.Fatal("wrong credential")
	}
	job.Detach = true
	if b, err = service.tunnel(t.Context(), node, &job); err != nil || len(b) != 0 {
		t.Fatal(err)
	}
}

func TestForkStagingOnNoexecTemporaryDirectory(t *testing.T) {
	script, err := binaryScript("https://example.org/releases")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(script, "mktemp -d /usr/local/bin/") || !strings.Contains(script, `mv -T "$tmp/$asset" /usr/local/bin/shoes`) {
		t.Fatal("the verified executable must stay on the destination filesystem")
	}
}

func TestCaddyCertificateProbe(t *testing.T) {
	for _, bad := range []string{"127.0.0.1", "https://example.org", "test.example.org:443", "example.org\ntrue"} {
		if _, err := caddyCertificateProbe(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	probe, err := caddyCertificateProbe("test.example.org")
	if err != nil || !strings.Contains(probe, "test.example.org:443:127.0.0.1") || strings.Contains(probe, "insecure") || !strings.Contains(probe, "https://test.example.org/") {
		t.Fatal(probe, err)
	}
}

func TestLocalHTTPProbeExcludesPlannedWebsite(t *testing.T) {
	s := config.Defaults()
	s.Port = 28270 // UDP can share the chosen TCP port.
	s.Web = &config.Web{Mode: "manual", HTTP: "127.0.0.1:28267", HTTPS: "[::]:28268", Status: 200}
	script := localHTTPProbe(s)
	raw, err := exec.Command("sh", "-c", `ss(){ if test "$3" = "sport = :28269";then echo busy; fi; }
`+script).Output()
	if err != nil || strings.TrimSpace(string(raw)) != "127.0.0.1:28270" {
		t.Fatal(string(raw), err)
	}
	for _, stub := range []string{"ss(){ return 1; }", "ss(){ echo busy; }"} {
		if exec.Command("sh", "-c", stub+"\n"+script).Run() == nil {
			t.Fatal("unverified port selected")
		}
	}
}

func TestPinnedGitHubRelease(t *testing.T) {
	installer := NewInstaller(nil)
	const want = "https://github.com/LazGate/laz-shoes/releases/download/v0.1.0"
	if installer.ReleaseBase != want {
		t.Fatalf("default source = %q", installer.ReleaseBase)
	}
	for _, base := range []string{want, want + "/", "https://mirror.example.org/custom"} {
		install, err := binaryScript(base)
		if err != nil {
			t.Fatal(err)
		}
		update, err := updateScript(base, util.New(), util.New())
		if err != nil {
			t.Fatal(err)
		}
		for _, script := range []string{install, update} {
			pinned := strings.TrimRight(base, "/") == want
			if strings.Contains(script, releaseSHA256) != pinned || !strings.Contains(script, "requires Linux amd64") {
				t.Fatalf("wrong platform or pinned digest for %s", base)
			}
			if !strings.Contains(script, "checksums.txt") || !strings.Contains(script, "hy2-management-v1") {
				t.Fatal("missing integrity checks")
			}
			if pinned && strings.Index(script, releaseSHA256) > strings.Index(script, "--version") {
				t.Fatal("artifact executed before checking pinned digest")
			}
			if out, err := exec.Command("sh", "-n", "-c", script).CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
		}
	}
	for _, source := range []string{want, "https://mirror.example.org"} {
		// The production release must be rejected before attempting HTTP or
		// installing dependencies on an unsupported architecture.
		cmd := exec.Command("sh", "-c", "uname() { echo aarch64; }; curl() { exit 91; }; "+ArtifactCheck(source, "https://agent.example.org"))
		if out, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState.ExitCode() != 23 || !strings.Contains(string(out), "Linux amd64") {
			t.Fatalf("expected early architecture rejection for %s: %s %v", source, out, err)
		}
	}
}
