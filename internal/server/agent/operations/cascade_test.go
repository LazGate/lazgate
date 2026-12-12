package operations

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"laz/internal/common/queue"
	"laz/internal/common/util"
)

type cascadeRuntimeProbe struct {
	calls          []string
	fail           string
	ready          bool
	rollbackFailed bool
}

func (r *cascadeRuntimeProbe) run(s string) error {
	r.calls = append(r.calls, s)
	if s == r.fail {
		return errors.New("test step failure")
	}
	return nil
}
func (r *cascadeRuntimeProbe) Prepare(_ context.Context, p *CascadeUpdate) error {
	p.Snapshot = json.RawMessage(`{"previous":"saved"}`)
	p.UpdateTunnel, p.UpdateRouting = true, true
	return r.run(CascadePrepare)
}
func (r *cascadeRuntimeProbe) Credentials(context.Context, CascadeUpdate) error {
	return r.run(CascadeCredentials)
}
func (r *cascadeRuntimeProbe) CredentialsReady(context.Context, CascadeUpdate) (bool, error) {
	return r.ready, r.run(CascadeWaitCredentials)
}
func (r *cascadeRuntimeProbe) Apply(_ context.Context, p CascadeUpdate) error {
	if len(p.Snapshot) == 0 {
		return errors.New("missing snapshot")
	}
	return r.run(CascadeApply)
}
func (r *cascadeRuntimeProbe) Verify(context.Context, CascadeUpdate) error {
	return r.run(CascadeTunnelVerify)
}
func (r *cascadeRuntimeProbe) ApplyTunnel(context.Context, CascadeUpdate) error {
	return r.run(CascadeTunnel)
}
func (r *cascadeRuntimeProbe) ApplyFirewall(context.Context, CascadeUpdate) error {
	return r.run(CascadeFirewall)
}
func (r *cascadeRuntimeProbe) ApplyRouting(ctx context.Context, p CascadeUpdate) error {
	return r.Apply(ctx, p)
}
func (r *cascadeRuntimeProbe) VerifyRouting(context.Context, CascadeUpdate) error {
	return r.run(CascadeRoutingVerify)
}
func (r *cascadeRuntimeProbe) Publish(context.Context, CascadeUpdate) error {
	return r.run(CascadePublish)
}
func (r *cascadeRuntimeProbe) Cleanup(context.Context, CascadeUpdate) error {
	return r.run(CascadeCleanup)
}
func (r *cascadeRuntimeProbe) Rollback(context.Context, CascadeUpdate) error {
	if r.rollbackFailed {
		return errors.New("restoration unavailable")
	}
	return r.run(CascadeRollback)
}

func TestCascadeConfirmedStepsAndRollback(t *testing.T) {
	for _, fail := range []string{"", CascadeCredentials, CascadeTunnel, CascadeApply, CascadeTunnelVerify, CascadeRoutingVerify, CascadePublish} {
		t.Run(fail, func(t *testing.T) {
			r := &cascadeRuntimeProbe{ready: true, fail: fail}
			h := CascadeHandler{Runtime: r}
			p := CascadeUpdate{OperationID: util.New(), NodeID: util.New(), Initiator: util.New(), DeadlineMS: time.Now().Add(SettingsStepLifetime).UnixMilli()}
			msg := p.Message(CascadePrepare)
			var result Result
			for i := 0; i < 10; i++ {
				var err error
				result, err = h.Handle(context.Background(), msg)
				if err != nil {
					t.Fatal(err)
				}
				if len(result.Next) == 0 {
					break
				}
				msg = result.Next[0]
			}
			if fail == "" {
				if !reflect.DeepEqual(r.calls, []string{CascadePrepare, CascadeCredentials, CascadeWaitCredentials, CascadeTunnel, CascadeTunnelVerify, CascadeFirewall, CascadeApply, CascadeRoutingVerify, CascadePublish, CascadeCleanup}) {
					t.Fatal(r.calls)
				}
				if result.Status != queue.StatusApplied {
					t.Fatal(result)
				}
			} else {
				if result.OperationState != "restored" || r.calls[len(r.calls)-1] != CascadeRollback {
					t.Fatal(result, r.calls)
				}
				for _, call := range r.calls {
					if call == CascadeCleanup {
						t.Fatal("revoked credentials after failed apply")
					}
				}
			}
		})
	}
}

func TestCascadeWaitAndFailedRollbackKeepRouteUnpublished(t *testing.T) {
	r := &cascadeRuntimeProbe{}
	h := CascadeHandler{Runtime: r}
	p := CascadeUpdate{OperationID: util.New(), NodeID: util.New(), DeadlineMS: time.Now().Add(time.Hour).UnixMilli()}
	result, err := h.Handle(context.Background(), p.Message(CascadeWaitCredentials))
	if err != nil || result.RetryAt.IsZero() || len(result.Next) != 0 {
		t.Fatal(result, err)
	}
	r.rollbackFailed = true
	result, err = h.Handle(context.Background(), p.Message(CascadeRollback))
	if err != nil || !result.KeepOperationLock || result.OperationState != "restore_failed" {
		t.Fatal(result, err)
	}
	r.fail = CascadeCleanup
	result, err = h.Handle(context.Background(), p.Message(CascadeCleanup))
	if err == nil || result.RetryAt.IsZero() || len(result.Next) != 0 {
		t.Fatal("cleanup must retry, not restore a revoked credential", result, err)
	}
}

type reinstallCascadeProbe struct {
	cascadeRuntimeProbe
	removeShared bool
}

func (r *reinstallCascadeProbe) PrepareReinstallation(ctx context.Context, p *CascadeUpdate) error {
	p.RemoveLink = false
	return r.Prepare(ctx, p)
}
func (r *reinstallCascadeProbe) ApplyTunnel(ctx context.Context, p CascadeUpdate) error {
	if p.Detach {
		r.removeShared = p.RemoveLink
		return r.run(CascadeReinstallTunnel)
	}
	return r.cascadeRuntimeProbe.ApplyTunnel(ctx, p)
}
func (r *reinstallCascadeProbe) ApplyRouting(ctx context.Context, p CascadeUpdate) error {
	if p.Detach {
		return r.run(CascadeReinstallRouting)
	}
	return r.cascadeRuntimeProbe.ApplyRouting(ctx, p)
}
func TestCascadeReinstallationResumesCleanupWithoutRemovingSharedTunnel(t *testing.T) {
	runtime := &reinstallCascadeProbe{}
	runtime.fail = CascadeReinstallTunnel
	h := CascadeReinstallationHandler{Runtime: runtime}
	p := CascadeUpdate{OperationID: util.New(), NodeID: util.New(), DeadlineMS: time.Now().Add(time.Hour).UnixMilli()}
	r, err := h.Handle(context.Background(), p.Message(CascadeReinstallPrepare))
	if err != nil || len(r.Next) != 1 {
		t.Fatal(r, err)
	}
	r, err = h.Handle(context.Background(), r.Next[0])
	if err != nil || len(r.Next) != 1 {
		t.Fatal(r, err)
	}
	if r.Next[0].Type != CascadeReinstallFirewall {
		t.Fatal(r)
	}
	r, err = h.Handle(context.Background(), r.Next[0])
	if err != nil || len(r.Next) != 1 {
		t.Fatal(r, err)
	}
	cleanup := r.Next[0]
	r, err = h.Handle(context.Background(), cleanup)
	if err != nil || r.Status != queue.StatusFailed {
		t.Fatal(r, err)
	}
	retry, err := PrepareContinuation("cascade.reinstall", cleanup, util.New(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	runtime.fail = ""
	r, err = h.Handle(context.Background(), retry)
	if err != nil || len(r.Next) != 1 || r.Next[0].Type != CascadeCredentials || runtime.removeShared {
		t.Fatal(r, err)
	}
	want := []string{CascadePrepare, CascadeReinstallRouting, CascadeFirewall, CascadeReinstallTunnel, CascadeReinstallTunnel}
	if !reflect.DeepEqual(runtime.calls, want) {
		t.Fatal(runtime.calls)
	}
}

type cancellingCascade struct {
	cascadeRuntimeProbe
	running bool
	err     error
}

func (r *cancellingCascade) CancelStages(context.Context, CascadeUpdate) (bool, error) {
	return r.running, r.err
}
func TestCascadeCancellationRetainsReservationUntilRemoteStop(t *testing.T) {
	p := CascadeUpdate{OperationID: util.New(), NodeID: util.New(), DeadlineMS: time.Now().Add(time.Hour).UnixMilli()}
	runtime := &cancellingCascade{running: true}
	h := CascadeHandler{Runtime: runtime}
	result, err := h.HandleCancellation(context.Background(), p.Message(CascadeTunnel))
	if err != nil || result.OperationState == "cancelled" || result.RetryAt.IsZero() || !result.KeepOperationLock {
		t.Fatal(result, err)
	}
	runtime.running = false
	runtime.err = errors.New("SSH lost")
	result, err = h.HandleCancellation(context.Background(), p.Message(CascadeTunnel))
	if err == nil || result.OperationState == "cancelled" || !result.KeepOperationLock {
		t.Fatal(result, err)
	}
	runtime.err = nil
	result, err = h.HandleCancellation(context.Background(), p.Message(CascadeTunnel))
	if err != nil || result.OperationState != "cancelled" {
		t.Fatal(result, err)
	}
}
