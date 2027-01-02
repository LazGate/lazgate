package shoes

import (
	"context"
	"fmt"
	"io"
	"net"
	"os"
	"sync"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/hysteria"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
	store "laz/internal/server/storage"
	"laz/internal/server/storage/transport"
)

func checkReinstallation(t *testing.T, ctx context.Context, installer *Installer, st *store.SecureStore, protected queue.Store, journal *transport.Store, state installState, docker func(string, string) string) {
	t.Helper()
	acme := "sha256sum /var/lib/shoes/acme/production/test.example.org/state.json; stat -c '%U:%G:%a' /var/lib/shoes/acme"
	before := docker("", acme)
	id, principal := util.New(), util.New()
	var replacement util.UUID
	err := journal.StartReinstallation(ctx, state.OperationID, id, principal, func(kind string, m queue.Message) (util.UUID, queue.Message, error) {
		updated, e := operations.EditInstallationSeed(m, installer.RefreshInstallationSeed)
		if e != nil {
			return util.UUID{}, queue.Message{}, e
		}
		seed, access, e := operations.InstallationCleanupSeed(updated, kind)
		if e != nil {
			return util.UUID{}, queue.Message{}, e
		}
		target, e := InstallationCleanupTarget(seed)
		if e != nil {
			return util.UUID{}, queue.Message{}, e
		}
		var bootstrap queue.Message
		replacement, bootstrap, e = ReinstallationSeed(id, principal, seed)
		if e != nil {
			return util.UUID{}, queue.Message{}, e
		}
		flow := operations.Reinstallation{OperationID: id, NodeID: state.NodeID, Kind: "shoes.install", ReplacementID: replacement, Target: target, Inner: bootstrap, Access: provisioning.SSHConfig{Host: target.Instance.Host, Port: target.Instance.SSHPort, User: target.Instance.SSHUser, PrivateKey: target.Instance.SSHKey}}

		if access != nil {
			flow.Access = *access
		}
		return target.Node.ID, flow.Message(operations.ReinstallAccess), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	runInstallQueue(t, ctx, protected, journal, st, installer, id, false, func(m queue.Message) { t.Fatalf("unexpected fresh install step %s", m.Type) })
	installed, e := st.GetActiveAgentInstallation(state.InstanceID)
	if e != nil || installed.ID != replacement || installed.ID == state.InstallationID {
		t.Fatal("incorrect replacement identity", e)
	}
	if before != docker("", acme) {
		t.Fatal("ACME state or identity changed")
	}
	docker("", `/var/tmp/go-client speedtest -c /var/tmp/go.yaml --data-size 131072 --disable-update-check >/var/tmp/reinstalled.log 2>&1
grep 'upload test complete' /var/tmp/reinstalled.log
grep 'download test complete' /var/tmp/reinstalled.log`)
	t.Log("reinstalled with new agent identity, original account, certificate and Go client")
}

func runInstallQueue(t *testing.T, ctx context.Context, protected queue.Store, journal *transport.Store, st *store.SecureStore, installer *Installer, id util.UUID, resumeDownload bool, prepare func(queue.Message)) operations.Operation {
	t.Helper()
	worker, err := operations.New(protected, journal, queue.ServerActorID, nil)
	if err != nil {
		t.Fatal(err)
	}
	worker.Markers = &operations.RemoteMarkers{Journal: journal, Store: st}
	worker.Register(operations.FinishOperationMarker, worker.Markers)
	worker.Register("shoes.install.bootstrap", operations.BootstrapHandlerFunc(installer.HandleBootstrap))
	for _, step := range []string{operations.InstallSystem, operations.InstallFirewall} {
		worker.Register(step, operations.InstallSystemHandler{Trust: st})
	}
	firstOrder := os.Getenv("SHOES_FIRST_ACME") == "1"
	for _, step := range InstallSteps {
		if firstOrder && step == "shoes.install.certificate" {
			worker.Register(step, &firstOrderHandler{installer: installer})
			continue
		}
		worker.Register(step, installer)
	}
	cleanup := hysteria.NewInstaller(st)
	worker.RegisterReinstallation(operations.ReinstallationHandler{Store: st, Cleanup: func(ctx context.Context, target operations.InstallationCleanupTarget) error {
		removal, e := hysteria.PrepareInstallationCleanup(target)
		if e != nil {
			return e
		}
		return cleanup.ExecuteHysteriaUninstallStep(ctx, hysteria.StepTypeUninstallCleanup, removal)
	}})
	// Inject test data on the test goroutine before the selected steps.
	handoff := make(chan queue.Message)
	ready := make(chan struct{})
	worker.Guard = func(c context.Context, m queue.Message) (*operations.Result, error) {
		t.Log(m.Type)
		if m.Type == operations.InstallSystem || m.Type == "shoes.install.register" || m.Type == "shoes.install.agent" {
			select {
			case handoff <- m:
			case <-c.Done():
				return nil, c.Err()
			}
			select {
			case <-ready:
			case <-c.Done():
				return nil, c.Err()
			}
		}
		return nil, nil
	}
	run, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); worker.Run(run) }()
	defer func() { stop(); <-done }()

	resumed := false
	tick := time.NewTicker(500 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-tick.C:
			status, err := journal.GetOperation(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if status.FinishedAtMS == 0 {
				continue
			}
			if firstOrder && !resumed && status.State == "failed" && status.CurrentStep == "shoes.install.certificate" && status.Continuation.Available {
				if err := journal.ContinueOperation(ctx, id, status.Initiator, status.AttemptID); err != nil {
					t.Fatal(err)
				}
				resumed = true
				t.Log("continued initial certificate wait after deadline")
				continue
			}
			if !resumed && resumeDownload && status.State == "failed" && status.CurrentStep == "shoes.install.binary" && status.Continuation.Available {
				if err := journal.ContinueOperation(ctx, id, status.Initiator, status.AttemptID); err != nil {
					t.Fatal(err)
				}
				resumed = true
				t.Log("continued interrupted download from checkpoint")
				continue
			}
			if status.State != "done" || len(status.Actions) == 0 {
				t.Fatalf("installation %s at %s, actions %d", status.State, status.CurrentStep, len(status.Actions))
			}
			if firstOrder && (!resumed || len(status.Attempts) != 2) {
				t.Fatal("missing initial certificate continuation")
			}
			return status
		case msg := <-handoff:
			prepare(msg)
			select {
			case ready <- struct{}{}:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
		}
	}
}

// Forward only this fixture's SSH port. A test can drop the active connection
// without interrupting the local HTTPS catalog or stopping the SSH daemon.
func forwardFixtureSSH(t *testing.T, port int, sessions *sync.Map, reject <-chan chan struct{}) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	go func() {
		for {
			client, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer client.Close()
				select {
				case dropped := <-reject:
					client.Close()
					close(dropped)
					return
				default:
				}
				server, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 5*time.Second)
				if err != nil {
					return
				}
				defer server.Close()
				sessions.Store(client, true)
				defer sessions.Delete(client)
				go func() { io.Copy(server, client); server.Close() }()
				io.Copy(client, server)
			}()
		}
	}()
	return l.Addr().(*net.TCPAddr).Port
}
