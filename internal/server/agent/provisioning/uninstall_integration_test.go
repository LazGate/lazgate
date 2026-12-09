package provisioning

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"laz/internal/common/util"
	"laz/internal/server/agent/provisioning/uninstall"
)

type fixtureConn struct {
	in      io.WriteCloser
	out     io.ReadCloser
	process *exec.Cmd
}

func (c *fixtureConn) Read(b []byte) (int, error)  { return c.out.Read(b) }
func (c *fixtureConn) Write(b []byte) (int, error) { return c.in.Write(b) }
func (c *fixtureConn) Close() error                { _ = c.in.Close(); _ = c.out.Close(); return nil }
func (*fixtureConn) LocalAddr() net.Addr {
	return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 12345}
}
func (*fixtureConn) RemoteAddr() net.Addr             { return &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 22} }
func (*fixtureConn) SetDeadline(time.Time) error      { return nil }
func (*fixtureConn) SetReadDeadline(time.Time) error  { return nil }
func (*fixtureConn) SetWriteDeadline(time.Time) error { return nil }

type cleanupRecorder struct {
	actions          []Action
	failResult       bool
	loseAfterUserdel bool
	receipt          bool
}

func (r *cleanupRecorder) RecordAction(_ context.Context, _ util.UUID, a Action) error {
	r.actions = append(r.actions, a)
	if r.loseAfterUserdel && a.State == "done" && strings.HasPrefix(a.Command, "userdel --force ") {
		return errors.New("fixture SSH observer disconnected after account removal")
	}
	if r.failResult && a.State == "done" && strings.Contains(a.Output, "LAZGATE_CLEANUP_RESULT_V1 success") {
		return errors.New("fixture journal failure")
	}
	return nil
}

func (r *cleanupRecorder) CleanupReceipt(context.Context, util.UUID, util.UUID) (bool, error) {
	return r.receipt, nil
}
func (r *cleanupRecorder) RecordCleanupReceipt(context.Context, util.UUID, util.UUID) error {
	r.receipt = true
	return nil
}

// This opt-in test deletes only the installation it creates in an explicitly
// named disposable container. It never uses real node credentials or VPS hosts.
func TestUninstallThroughManagementSSH(t *testing.T)          { testUninstallSSH(t, "retry") }
func TestUninstallReceiptSurvivesJournalFailure(t *testing.T) { testUninstallSSH(t, "journal") }
func TestUninstallRecoversAfterSSHDisconnect(t *testing.T)    { testUninstallSSH(t, "disconnect") }
func testUninstallSSH(t *testing.T, scenario string) {
	failResult := scenario != "retry"
	container := os.Getenv("LAZGATE_UNINSTALL_CONTAINER")
	if container == "" {
		t.Skip("requires dedicated disposable systemd container")
	}
	if container != "lazgate-uninstall-check-20261202" {
		t.Fatal("unrecognized fixture; refusing takeover")
	}
	docker := func(input string, args ...string) string {
		t.Helper()
		cmd := exec.Command("docker", args...)
		if input != "" {
			cmd.Stdin = strings.NewReader(input)
		}
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("docker %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	// Dedicated fixture script refuses any pre-existing installation/account.
	docker("", "cp", "../../../installer/caddy-uninstall.sh", container+":/root/caddy-uninstall.sh")
	docker("", "cp", "uninstall/host.py", container+":/root/host.py")
	docker("", "cp", "uninstall/host_integration.py", container+":/root/host_integration.py")
	component := uninstall.Hysteria
	setup := "--prepare-ssh"
	if !failResult {
		component = uninstall.Amnezia
		setup = "--prepare-partial-amnezia"
		procedure, err := uninstall.Script(component)
		if err != nil {
			t.Fatal(err)
		}
		if legacy := os.Getenv("LAZGATE_UNINSTALL_LEGACY_AMNEZIA"); legacy != "" {
			raw, err := os.ReadFile(legacy)
			if err != nil {
				t.Fatal(err)
			}
			procedure = string(raw)
		}
		docker(procedure, "exec", "-i", container, "sh", "-c", "cat >/root/amnezia-fixture.sh")
	}
	prepared := docker("", "exec", "-e", "LAZGATE_UNINSTALL_FIXTURE=1", container, "python3", "-B", "/root/host_integration.py", setup)
	lines := strings.Split(strings.TrimSpace(prepared), "\n")
	installation, err := util.Parse(lines[len(lines)-1])
	if err != nil {
		t.Fatal(err)
	}
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	user := "lazgate-" + string(component) + "-agent"
	docker(string(ssh.MarshalAuthorizedKey(signer.PublicKey())), "exec", "-i", container, "sh", "-c", "install -d -m 700 -o "+user+" -g "+user+" /home/"+user+"/.ssh; cat >/home/"+user+"/.ssh/authorized_keys; chown "+user+":"+user+" /home/"+user+"/.ssh/authorized_keys; chmod 600 /home/"+user+"/.ssh/authorized_keys")
	hostKeyText := docker("", "exec", container, "cat", "/etc/ssh/ssh_host_ed25519_key.pub")
	hostKey, _, _, _, err := ssh.ParseAuthorizedKey([]byte(hostKeyText))
	if err != nil {
		t.Fatal(err)
	}
	docker("", "exec", container, "install", "-d", "-m", "755", "/run/sshd")
	cmd := exec.Command("docker", "exec", "-i", container, "/usr/sbin/sshd", "-i", "-e")
	var sshdLog bytes.Buffer
	cmd.Stderr = &sshdLog
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	stream := &fixtureConn{in: in, out: out, process: cmd}
	t.Cleanup(func() { _ = stream.Close(); _ = cmd.Wait() })
	connection, channels, requests, err := ssh.NewClientConn(stream, "fixture", &ssh.ClientConfig{User: user, Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: ssh.FixedHostKey(hostKey), HostKeyAlgorithms: []string{ssh.KeyAlgoED25519}})
	if err != nil {
		t.Fatalf("SSH: %v\n%s", err, sshdLog.String())
	}
	client := ssh.NewClient(connection, channels, requests)
	defer client.Close()
	recorder := &cleanupRecorder{failResult: scenario == "journal", loseAfterUserdel: scenario == "disconnect"}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ctx = WithActionRecorder(ctx, recorder, util.New(), "hysteria.uninstall.cleanup")
	op := util.New()
	ctx = WithOperationMarker(ctx, "vpn.cleanup", op)
	markerScript, err := OperationMarkerScript("claim", "vpn.cleanup", op)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = RunCleanupMarkerSSH(ctx, client, op, markerScript); err != nil {
		t.Fatal(err)
	}
	if err := RunUninstall(ctx, client, component, installation); err == nil || !strings.Contains(err.Error(), "PublicBaseURL") {
		t.Fatalf("missing delivery route accepted: %v", err)
	}
	docker("", "exec", container, "id", user)
	var rejectProbe atomic.Bool
	rejectProbe.Store(scenario == "journal")
	permit := "fixture-public-permit"
	probeHash := sha256.Sum256([]byte("ready"))
	ack := "fixture-panel-ack"
	ackHash := sha256.Sum256([]byte(ack))
	delivered := make(chan bool, 1)
	{
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var envelope struct {
				Permit, Signature string
				Payload           struct {
					CleanupResult
					Purpose string
				}
			}
			if json.NewDecoder(r.Body).Decode(&envelope) != nil || envelope.Permit != permit || envelope.Signature == "" || envelope.Payload.Operation != op || envelope.Payload.Installation != installation {
				http.Error(w, "bad request", 403)
				return
			}
			if envelope.Payload.Purpose == "probe" {
				if rejectProbe.Load() {
					io.WriteString(w, "wrong acknowledgement")
					return
				}
				io.WriteString(w, "ready")
				return
			}
			if _, err := envelope.Payload.StageActions(); err != nil {
				http.Error(w, "bad receipt", 400)
				return
			}
			io.WriteString(w, ack)
			select {
			case delivered <- true:
			default:
			}
		}))
		defer server.Close()
		ctx = WithReceiptDelivery(ctx, func(_, _ util.UUID, key SSHHostKey) *ReceiptDelivery {
			return &ReceiptDelivery{URL: strings.Replace(server.URL, "127.0.0.1", "host.docker.internal", 1), HostKey: key, Permit: permit, ProbeHash: hex.EncodeToString(probeHash[:]), AckHash: hex.EncodeToString(ackHash[:]), Operation: op, Installation: installation}
		}, installation, SSHHostKey(strings.TrimSpace(string(ssh.MarshalAuthorizedKey(hostKey)))))
	}
	if !failResult {
		uid := strings.TrimSpace(docker("", "exec", container, "id", "-u", user))
		docker("", "exec", container, "systemctl", "start", "user@"+uid+".service")
		userCommand := func(args ...string) string {
			return docker("", append([]string{"exec", "--user", uid, "--env", "XDG_RUNTIME_DIR=/run/user/" + uid, container}, args...)...)
		}
		userCommand("systemd-run", "--user", "--unit=fixture-independent", "--collect", "/bin/sleep", "300")
		pid := strings.TrimSpace(userCommand("systemctl", "--user", "show", "-p", "MainPID", "--value", "fixture-independent.service"))
		err = RunUninstall(ctx, client, component, installation)
		if err == nil || !strings.Contains(err.Error(), "PID "+pid+" (sleep)") {
			t.Fatalf("missing blocker PID: %v", err)
		}
		docker("", "exec", container, "id", user)
		userCommand("systemctl", "--user", "stop", "fixture-independent.service")
	}
	if rejectProbe.Load() {
		if err := RunUninstall(ctx, client, component, installation); err == nil || !strings.Contains(err.Error(), "invalid LazGate receipt acknowledgement") {
			t.Fatalf("failed delivery probe: %v", err)
		}
		docker("", "exec", container, "id", user)
		rejectProbe.Store(false)
	}
	err = RunUninstall(ctx, client, component, installation)
	if failResult {
		if err == nil {
			t.Fatal("journal failure reported success")
		}
		root := "/var/lib/lazgate-cleanup/" + installation.String()
		docker("", "exec", container, "sh", "-ec", "! id "+user+" && test -f "+root+"/result.json")
		var fields map[string]any
		metadata := docker("", "exec", container, "cat", root+"/delivery.json")
		if err := json.Unmarshal([]byte(metadata), &fields); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"url", "operation", "installation", "permit", "host_key", "probe_hash", "ack_hash"} {
			if _, ok := fields[name]; !ok {
				t.Fatalf("missing public delivery field %s", name)
			}
			delete(fields, name)
		}
		if len(fields) != 0 {
			t.Fatal("unexpected saved delivery material")
		}
		if scenario == "journal" {
			docker("", "restart", container)
			docker("", "exec", container, "systemctl", "is-enabled", "lazgate-cleanup-receipt-"+installation.String()+".timer")
		}
		docker("", "exec", container, "systemctl", "start", "lazgate-cleanup-receipt-"+installation.String()+".service")
		select {
		case <-delivered:
		default:
			t.Fatal("panel did not receive saved result")
		}
		docker("", "exec", container, "test", "!", "-e", root)
		docker("", "exec", container, "test", "!", "-e", "/run/lazgate-cleanup-receipt-"+installation.String())
		for _, action := range recorder.actions {
			if strings.Contains(action.Command+action.Output, permit) {
				t.Fatal("receipt credential leaked into journal")
			}
		}
		return
	}
	if err != nil {
		for _, a := range recorder.actions {
			if a.State != "running" {
				t.Logf("%s: %s %s", a.Command, a.State, a.Output)
			}
		}
		t.Fatal(err)
	}
	var history []string
	seen := map[util.UUID]Action{}
	interfaceChecks := 0
	for _, a := range recorder.actions {
		if a.Command == "ip -j link show" && a.State == "done" {
			interfaceChecks++
			if a.Name != "Check whether awg0 remains after tunnel removal" {
				t.Fatal("missing interface check purpose", a.Name)
			}
		}
		if a.Kind == "cleanup_stage" && a.State != "running" {
			if earlier, ok := seen[a.ID]; ok {
				if earlier.StartedAtMS != a.StartedAtMS || earlier.FinishedAtMS != a.FinishedAtMS || earlier.State != a.State {
					t.Fatal("checkpoint replay rewrote run history")
				}
				continue
			}
			seen[a.ID] = a
			history = append(history, a.Name+"="+a.State)
		}
	}
	if interfaceChecks != 1 {
		t.Fatalf("expected one interface check, got %d", interfaceChecks)
	}
	if strings.Join(history, ",") != "resources=done,shared=done,account=failed,account=done,confirm=done" {
		t.Fatalf("unexpected stage history %v", history)
	}
	found := false
	for _, a := range recorder.actions {
		if a.Kind == "ssh.script" && (!strings.Contains(a.Command, "/bin/sh /run/") || !strings.Contains(a.Command, "# Exec")) {
			t.Fatal("missing staged script path and invocation")
		}
		if strings.Contains(a.Command, "userdel --force "+user) && a.State == "done" && a.ExitCode != nil && *a.ExitCode == 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("management account deletion was not observed in the journal")
	}
	docker("", "exec", container, "sh", "-ec", "test -z \"$(find /run -maxdepth 1 -type d \\( -name 'lazgate-cleanup-"+installation.String()+"-*' -o -name 'lazgate-marker-"+op.String()+"-*' \\) -print -quit)\"; ! id "+user+" >/dev/null 2>&1; test ! -e /var/lib/lazgate; test ! -e /var/lib/lazgate-cleanup/"+installation.String())
}
