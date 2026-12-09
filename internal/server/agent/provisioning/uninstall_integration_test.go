package provisioning

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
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
	actions    []Action
	failResult bool
	receipt    bool
}

func (r *cleanupRecorder) RecordAction(_ context.Context, _ util.UUID, a Action) error {
	r.actions = append(r.actions, a)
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
func TestUninstallThroughManagementSSH(t *testing.T)          { testUninstallSSH(t, false) }
func TestUninstallReceiptSurvivesJournalFailure(t *testing.T) { testUninstallSSH(t, true) }
func testUninstallSSH(t *testing.T, failResult bool) {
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
	docker("", "cp", "uninstall/host.py", container+":/root/host.py")
	docker("", "cp", "uninstall/host_integration.py", container+":/root/host_integration.py")
	prepared := docker("", "exec", "-e", "LAZGATE_UNINSTALL_FIXTURE=1", container, "python3", "-B", "/root/host_integration.py", "--prepare-ssh")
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
	user := "lazgate-hysteria-agent"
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
	recorder := &cleanupRecorder{failResult: failResult}
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	ctx = WithActionRecorder(ctx, recorder, util.New(), "hysteria.uninstall.cleanup")
	err = RunUninstall(ctx, client, uninstall.Hysteria, installation)
	if failResult {
		if err == nil {
			t.Fatal("journal failure reported success")
		}
		root := "/var/lib/lazgate-cleanup/" + installation.String()
		docker("", "exec", container, "python3", "-c", "import json,pathlib; p=pathlib.Path('"+root+"'); assert json.loads((p/'result.json').read_text())['state']=='success'; assert (p/'procedure.sh').exists()")
		// Administrator recovery uses the retained procedure; no downloads and no
		// attempt to reuse the removed management account.
		docker("ACK\n", "exec", "-i", container, "sh", root+"/procedure.sh", "cleanup", installation.String())
		docker("", "exec", container, "test", "!", "-e", root)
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
	found := false
	for _, a := range recorder.actions {
		if strings.Contains(a.Command, "userdel --force "+user) && a.State == "done" && a.ExitCode != nil && *a.ExitCode == 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("management account deletion was not observed in the journal")
	}
	docker("", "exec", container, "sh", "-ec", "! id "+user+" >/dev/null 2>&1; test ! -e /var/lib/lazgate; test ! -e /var/lib/lazgate-cleanup/"+installation.String())
}
