package hysteria

import (
	"context"
	"errors"
	"laz/internal/server/agent/common/cascade"
	"laz/internal/server/agent/operations"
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

func TestExplicitRemovalRequiresSuccessfulCleanup(t *testing.T) {
	for _, stage := range []string{"stale", "failed", "pending", "success"} {
		t.Run(stage, func(t *testing.T) {
			stub := &cleanupOnlyStub{}
			if stage == "failed" {
				stub.err = errors.New("failed")
			}
			finalized := false
			h := HysteriaUninstallHandler{Uninstaller: stub,
				CheckRemoval: func(context.Context, util.UUID, util.UUID, cascade.Removal) error {
					if stage == "stale" {
						return errors.New("stale")
					}
					return nil
				},
				FinishRemoval: func(context.Context, util.UUID, util.UUID, cascade.Removal) error {
					if !stub.called || stub.err != nil {
						t.Fatal("early finalization")
					}
					if stage == "pending" {
						return operations.ErrCascadePending
					}
					finalized = true
					return nil
				},
			}
			m := NewVPNRemovalMessage(util.New(), UninstallState{NodeID: util.New(), InstallationID: util.New()}, cascade.Removal{})
			r, e := h.Handle(t.Context(), m)
			if !errors.Is(e, stub.err) || stub.called != (stage != "stale") || finalized != (stage == "success") {
				t.Fatalf("called %v finalized %v err %v", stub.called, finalized, e)
			}
			if stage == "pending" && (r.Status != transportstore.StatusPending || r.RetryAt.IsZero()) {
				t.Fatal(r)
			}
			if stage == "success" && (r.Status != transportstore.StatusApplied || r.ConfigurationEvidence["remove_registration"] != true) {
				t.Fatal(r)
			}
		})
	}
}
