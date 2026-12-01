package hysteria

import (
	"context"
	"encoding/json"
	"net"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/agent/operations"
	"laz/internal/server/agent/provisioning"
)

func TestQueuedBootstrapUsesSavedSSHAddressAndPort(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	connected := make(chan struct{})
	go func() {
		conn, err := listener.Accept()
		if err != nil {
			return
		}
		close(connected)
		conn.Close() // Stop before authentication or any remote mutation.
	}()
	seed, _ := json.Marshal(InstallState{Input: InstallInput{SSHHost: "192.0.2.99", SSHPort: 22}})
	payload, _ := json.Marshal(operations.BootstrapJob{OperationID: util.New(), Seed: seed, Access: provisioning.SSHConfig{Host: "127.0.0.1", Port: listener.Addr().(*net.TCPAddr).Port, User: "root", Password: "fixture"}})
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = NewInstaller(queuedBootstrapTrust{}).HandleBootstrap(ctx, queue.Message{Payload: payload})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-connected:
	default:
		t.Fatal("queued bootstrap did not use the saved SSH endpoint")
	}
}

// Handshake deliberately fails before this fixture's key is used.
type queuedBootstrapTrust struct{ InstallStore }

func (queuedBootstrapTrust) GetSSHHostKey(string, int) (provisioning.SSHHostKey, error) {
	return provisioning.SSHHostKey("fixture"), nil
}

type activeCertificateInstaller struct {
	sequenceInstaller
	active bool
	calls  int
}

func (i *activeCertificateInstaller) CancelCertificate(context.Context, InstallState) error {
	i.calls++
	if i.active {
		return provisioning.ErrCertificatePending
	}
	return nil
}
func TestCancellationWaitsForActiveCertificateTransaction(t *testing.T) {
	i := &activeCertificateInstaller{active: true}
	h := HysteriaInstallHandler{Installer: i}
	payload, _ := json.Marshal(HysteriaInstallPayload{State: InstallState{InstallationID: util.New()}})
	m := queue.Message{Type: StepTypeCertificate, Payload: payload}
	result, err := h.HandleCancellation(context.Background(), m)
	if err == nil || result.Status != queue.StatusPending || result.OperationState == "cancelled" || result.RetryAt.IsZero() {
		t.Fatal("active transaction not protected", result, err)
	}
	i.active = false
	result, err = h.HandleCancellation(context.Background(), m)
	if err != nil || result.OperationState != "cancelled" || i.calls != 2 {
		t.Fatal("cancellation did not finish", result, err)
	}
}

func TestInstallationDomainCanonicalizesExplicitAndGeneratedNames(t *testing.T) {
	for _, tc := range []struct {
		input Hysteria2Request
		want  string
	}{
		{Hysteria2Request{PublicDomain: " VPN.Example.COM "}, "vpn.example.com"},
		{Hysteria2Request{SSHHost: "::ffff:192.0.2.1"}, "h2.192-0-2-1.sslip.io"},
	} {
		if got := tc.input.InstallationDomain(); got != tc.want {
			t.Fatalf("got %s want %s", got, tc.want)
		}
	}
}
