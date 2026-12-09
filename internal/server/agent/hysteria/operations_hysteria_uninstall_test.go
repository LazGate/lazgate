package hysteria

import (
	"context"
	"errors"
	"laz/internal/server/agent/provisioning"
	"testing"

	transportstore "laz/internal/common/queue"
	"laz/internal/common/util"
	"laz/internal/server/common/model"
)

type cleanupOnlyStub struct {
	err     error
	called  bool
	deleted bool
}

func (s *cleanupOnlyStub) ExecuteHysteriaUninstallStep(context.Context, string, UninstallState) error {
	s.called = true
	return s.err
}

// Deliberately implement the old capability too: dispatch must never call it.
func (s *cleanupOnlyStub) SoftDeletePreparedNode(UninstallState) (model.Node, error) {
	s.deleted = true
	return model.Node{}, nil
}
func TestUninstallPreservesRegistration(t *testing.T) {
	for _, failure := range []bool{false, true} {
		t.Run(map[bool]string{false: "success", true: "failure"}[failure], func(t *testing.T) {
			stub := &cleanupOnlyStub{}
			if failure {
				stub.err = errors.New("cleanup failed")
			}
			msg := NewHysteriaUninstallMessage(util.New(), UninstallState{NodeID: util.New()})
			result, err := (HysteriaUninstallHandler{Uninstaller: stub}).Handle(context.Background(), msg)
			if !stub.called || stub.deleted {
				t.Fatalf("cleanup=%v registration deleted=%v", stub.called, stub.deleted)
			}
			if !errors.Is(err, stub.err) {
				t.Fatalf("error=%v", err)
			}
			if failure && result.Status == transportstore.StatusApplied {
				t.Fatal("failed cleanup reported applied")
			}
			if !failure && result.Status != transportstore.StatusApplied {
				t.Fatal("successful cleanup not applied")
			}
		})
	}
}

func TestCleanupArgumentLimitDoesNotRetry(t *testing.T) {
	stub := &cleanupOnlyStub{err: provisioning.ErrScriptArgumentLimit}
	result, err := (HysteriaUninstallHandler{Uninstaller: stub}).Handle(context.Background(), NewHysteriaUninstallMessage(util.New(), UninstallState{NodeID: util.New()}))
	if err != nil || result.Status != transportstore.StatusFailed || !result.RetryAt.IsZero() || !stub.called {
		t.Fatalf("unexpected retry: %+v %v", result, err)
	}
}
