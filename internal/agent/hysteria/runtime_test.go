package hysteria

import (
	"context"
	pb "laz/generated/nodeproto/agentcommon"
	"laz/internal/agent/hysteria/native"
	"laz/internal/common/protocol"
	"testing"
	"time"
)

func TestRuntimeRestartUsesLocalVPNMutex(t *testing.T) {
	entered := make(chan struct{}, 1)
	var vpn *localVPN
	vpn = &localVPN{Client: native.New(native.Options{Run: func(context.Context, string, ...string) ([]byte, error) {
		if vpn.mu.TryLock() {
			vpn.mu.Unlock()
			t.Error("restart executed without scenario mutex")
		}
		entered <- struct{}{}
		return []byte("restarted"), nil
	}})}
	executor := newRuntimeExecutor(vpn)
	vpn.mu.Lock()
	started := make(chan struct{})
	done := make(chan *pb.RuntimeCommandResult, 1)
	go func() {
		close(started)
		done <- executor.Execute(context.Background(), &pb.RuntimeCommand{Type: protocol.RestartVPN})
	}()
	<-started
	select {
	case <-entered:
		vpn.mu.Unlock()
		t.Fatal("restart bypassed scenario mutex")
	case <-time.After(30 * time.Millisecond):
	}
	vpn.mu.Unlock()
	select {
	case result := <-done:
		if result.Status != "ok" || result.Message != "restarted" {
			t.Fatal(result)
		}
	case <-time.After(time.Second):
		t.Fatal("restart deadlocked")
	}
	if !vpn.mu.TryLock() {
		t.Fatal("restart did not release mutex")
	}
	vpn.mu.Unlock()
}

func TestRuntimeLogsUseCommonSanitizer(t *testing.T) {
	vpn := &localVPN{Client: native.New(native.Options{Run: func(context.Context, string, ...string) ([]byte, error) { return []byte("password=sensitive"), nil }})}
	result := newRuntimeExecutor(vpn).Execute(context.Background(), &pb.RuntimeCommand{Type: protocol.CollectLogs})
	if result.Status != "ok" || result.Message != "<redacted>" {
		t.Fatal(result)
	}
}
